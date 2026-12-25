//go:build linux

package wayland

import (
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
)

const (
	primaryManager = "zwp_primary_selection_device_manager_v1"
	primaryDev     = "zwp_primary_selection_device_v1"
	primarySrc     = "zwp_primary_selection_source_v1"
	primaryOff     = "zwp_primary_selection_offer_v1"
)

// setPrimary makes another client's offer with mimes the primary selection.
func (fc *fakeComp) setPrimary(dev uint32, mimes ...string) uint32 {
	id := fc.newServerObject(primaryOff)
	b := event(dev, 0, id) // data_offer
	for _, m := range mimes {
		b = append(b, event(id, 0, m)...)
	}
	fc.sendRaw(append(b, event(dev, 1, id)...)) // selection
	return id
}

func readPrimary(t *testing.T, h *harness) <-chan readResult {
	t.Helper()
	h.fc.sync()
	ch := make(chan readResult, 1)
	h.ui(func() {
		h.b.Clipboard().(platform.PrimarySelection).ReadPrimary(func(s string, err error) { ch <- readResult{s, err} })
	})
	return ch
}

func writePrimary(t *testing.T, h *harness, text string) (err error) {
	t.Helper()
	h.ui(func() { err = h.b.Clipboard().(platform.PrimarySelection).WritePrimary(text) })
	return err
}

func TestPrimarySelection(t *testing.T) {
	h := newHarness(t, append(keyboardGlobals(), fakeGlobal{iface: primaryManager, version: 1}))
	kb, _ := kbSetup(t, h, "us", 0, 0)
	dev := h.fc.id(primaryDev)
	if dev == 0 {
		t.Fatal("no primary selection device was created")
	}

	// Another client's.
	theirs := h.fc.setPrimary(dev, "text/html", "UTF8_STRING")
	ch := readPrimary(t, h)
	r := h.fc.until(primaryOff + ".receive")
	rec := r[len(r)-1]
	if rec.id != theirs || rec.args[0].(string) != "UTF8_STRING" {
		t.Errorf("receive %v, want UTF8_STRING from %d", rec, theirs)
	}
	fd := int(rec.args[1].(fdArg))
	unix.Write(fd, []byte("theirs ✓"))
	unix.Close(fd)
	if got := wait(t, ch); got.err != nil || got.text != "theirs ✓" {
		t.Errorf("ReadPrimary = %q, %v", got.text, got.err)
	}

	// A compositor that says it again: the offer is destroyed once.
	h.fc.send(dev, 1, theirs)
	h.fc.until(primaryOff + ".destroy")
	h.fc.quiet(20*time.Millisecond, primaryOff+".destroy")

	// Ours: with the serial of the latest input (a key press), served, and
	// read from memory.
	h.fc.sendRaw(cat(keyMsg(kb, keyA, 1), keyMsg(kb, keyA, 0)))
	expectKey(t, h)
	expectKey(t, h)
	if err := writePrimary(t, h, "mine"); err != nil {
		t.Fatal(err)
	}
	r = h.fc.until(primaryDev + ".set_selection")
	src := h.fc.id(primarySrc)
	if s := r[len(r)-1]; s.u(0) != src || s.u(1) != 100 {
		t.Errorf("set_selection %v, want source %d with the serial 100", s, src)
	}
	marker := ""
	for _, q := range r {
		if q.is(primarySrc + ".offer") {
			marker = q.args[0].(string) // the last one
		}
	}
	if !strings.HasPrefix(marker, markerPrefix) {
		t.Errorf("the source offers no marker: %v", names(r))
	}
	var p [2]int
	if err := unix.Pipe2(p[:], unix.O_CLOEXEC); err != nil {
		t.Fatal(err)
	}
	h.fc.sendFds(event(src, 0, "UTF8_STRING"), p[1]) // send
	unix.Close(p[1])
	if got := waitBytes(t, readAllFd(p[0])); string(got) != "mine" {
		t.Errorf("served %q", got)
	}
	// The compositor echoes it, then says it is empty to a client without the
	// focus.
	h.fc.setPrimary(dev, "text/plain", marker)
	h.fc.send(dev, 1, uint32(0))
	if got := wait(t, readPrimary(t, h)); got.err != nil || got.text != "mine" {
		t.Errorf("our own: ReadPrimary = %q, %v", got.text, got.err)
	}
	h.fc.quiet(50*time.Millisecond, primaryOff+".receive")

	// Taken by another: cancelled, then empty.
	h.fc.sendRaw(cat(event(src, 1), event(dev, 1, uint32(0))))
	if r := h.fc.until(primarySrc + ".destroy"); r[len(r)-1].id != src {
		t.Errorf("destroyed %v, want the cancelled source %d", r[len(r)-1], src)
	}
	if got := wait(t, readPrimary(t, h)); got.err != nil || got.text != "" {
		t.Errorf("after cancelled: ReadPrimary = %q, %v", got.text, got.err)
	}
}

// A compositor without the protocol has no primary selection.
func TestPrimarySelectionUnsupported(t *testing.T) {
	h := newHarness(t, clipboardGlobals(false))
	clipSetup(t, h)
	if err := writePrimary(t, h, "x"); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("WritePrimary: %v, want ErrUnsupported", err)
	}
	if got := wait(t, readPrimary(t, h)); !errors.Is(got.err, platform.ErrUnsupported) {
		t.Errorf("ReadPrimary: %v, want ErrUnsupported", got.err)
	}
}
