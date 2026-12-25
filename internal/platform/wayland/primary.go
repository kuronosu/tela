//go:build linux

package wayland

import (
	"fmt"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/wayland/protocols"
)

// The primary selection (platform.PrimarySelection) is
// zwp_primary_selection_v1, a copy of wl_data_device without drag and drop:
// it carries text, under the targets of the clipboard's, and what clipboard.go
// says of ownership, of reading our own selection and of the pipes holds. One
// thing differs: a client that loses the keyboard focus is told that the
// selection is empty, so that event says nothing about our own (its source is
// cancelled when another takes it).

// errNoPrimary is reported when the compositor has no primary selection.
var errNoPrimary = fmt.Errorf("wayland: the compositor has no zwp_primary_selection_device_manager_v1 or no seat: %w", platform.ErrUnsupported)

// primaryDevice is the primary selection of a seat; see dataDevice.
type primaryDevice struct {
	s  *seat
	wl *protocols.ZwpPrimarySelectionDeviceV1

	announced *primaryOffer // by data_offer, until the selection event after it
	selection *primaryOffer
	source    *primarySource
	own       bool
}

type primaryOffer struct {
	wl    *protocols.ZwpPrimarySelectionOfferV1
	mimes []string
}

type primarySource struct {
	*dataSource
	wl *protocols.ZwpPrimarySelectionSourceV1
}

func (o *primaryOffer) destroy() {
	if o != nil && !o.wl.Destroyed() {
		o.wl.Destroy()
	}
}

func (b *Backend) bindPrimaryManager(name uint32) {
	if b.primaryManager != nil {
		return
	}
	b.primaryManager = protocols.WlRegistryBind[protocols.ZwpPrimarySelectionDeviceManagerV1](b.registry, name, 1)
	for _, s := range b.seats {
		s.attachPrimary()
	}
}

// attachPrimary creates the seat's device, once the seat and the manager both
// exist.
func (s *seat) attachPrimary() {
	if s.primary != nil || s.b.primaryManager == nil {
		return
	}
	d := &primaryDevice{s: s, wl: s.b.primaryManager.GetDevice(s.wl)}
	d.wl.SetDataOfferHandler(func(e protocols.ZwpPrimarySelectionDeviceV1DataOfferEvent) {
		o := &primaryOffer{wl: e.Offer}
		o.wl.SetOfferHandler(func(m protocols.ZwpPrimarySelectionOfferV1OfferEvent) { o.mimes = append(o.mimes, m.MimeType) })
		d.announced.destroy()
		d.announced = o
	})
	d.wl.SetSelectionHandler(d.onSelection)
	s.primary = d
}

func (d *primaryDevice) release() {
	d.announced.destroy()
	d.selection.destroy()
	if d.source != nil {
		d.source.wl.Destroy()
	}
	d.wl.Destroy()
	*d = primaryDevice{s: d.s, wl: d.wl}
}

func (d *primaryDevice) onSelection(e protocols.ZwpPrimarySelectionDeviceV1SelectionEvent) {
	o := d.announced
	d.announced = nil
	d.selection.destroy()
	d.selection = nil
	switch {
	case e.Id == nil:
		o.destroy()
	case o == nil || o.wl != e.Id:
		o.destroy()
		d.own = false
		if !e.Id.Destroyed() { // else d.selection, said again
			e.Id.Destroy() // not announced: a compositor bug; no MIME types
		}
	case d.source != nil && (&dataOffer{mimes: o.mimes}).has(d.source.marker):
		d.own = true
		o.destroy()
	default:
		d.own = false
		d.selection = o
	}
}

// set makes text the seat's primary selection, with the serial of its latest
// input event.
func (d *primaryDevice) set(text string) {
	b := d.s.b
	src := &primarySource{wl: b.primaryManager.CreateSource()}
	src.dataSource = b.serveData(platform.TextData(text), src.wl.Offer)
	src.wl.SetSendHandler(func(e protocols.ZwpPrimarySelectionSourceV1SendEvent) { b.serve(src.dataSource, e.MimeType, e.Fd) })
	src.wl.SetCancelledHandler(func(protocols.ZwpPrimarySelectionSourceV1CancelledEvent) {
		src.wl.Destroy()
		if d.source == src {
			d.source, d.own = nil, false
		}
	})
	d.wl.SetSelection(src.wl, d.s.serial)
	if d.source != nil {
		d.source.wl.Destroy() // replaced, as clipboard.go's
	}
	d.source, d.own = src, true
}

// read reads the primary selection's text. done is always posted.
func (d *primaryDevice) read(done func(string, error)) {
	b := d.s.b
	if d.own && d.source != nil {
		text, _ := d.source.data.Text()
		b.loop.Post(func() { done(text, nil) })
		return
	}
	mime := ""
	if d.selection != nil {
		mime = chooseMime(d.selection.mimes)
	}
	if mime == "" {
		b.loop.Post(func() { done("", nil) }) // empty, or no text in it
		return
	}
	b.readOffer(d.selection.wl.Receive, mime, func(data []byte, err error) {
		if err != nil {
			done("", err)
			return
		}
		done(decodeText(data, mime), nil)
	})
}

// --- platform.PrimarySelection ---

var _ platform.PrimarySelection = clipboard{}

// primaryDevice is clipboardDevice for the primary selection.
func (b *Backend) primaryDevice() *primaryDevice {
	var first *primaryDevice
	for _, s := range b.seats {
		if s.primary == nil {
			continue
		}
		if s.kbd != nil && s.kbd.focus != nil {
			return s.primary
		}
		if first == nil {
			first = s.primary
		}
	}
	return first
}

// ReadPrimary reads the primary selection's text.
func (c clipboard) ReadPrimary(done func(string, error)) {
	if d := c.b.primaryDevice(); d != nil {
		d.read(done)
		return
	}
	c.b.loop.Post(func() { done("", errNoPrimary) })
}

// WritePrimary makes text the primary selection.
func (c clipboard) WritePrimary(text string) error {
	d := c.b.primaryDevice()
	if d == nil {
		return errNoPrimary
	}
	d.set(text)
	return nil
}
