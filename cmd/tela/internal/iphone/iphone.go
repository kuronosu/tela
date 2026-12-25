// Package iphone talks to an iPhone or iPad connected by cable, for
// tela run -ios (ADR-420): it lists the phones, installs an app, reads the
// app's Documents and the provisioning profiles. It needs none of
// libimobiledevice's tools, only the usbmuxd service that shares the cable:
// part of macOS, Apple's driver on Windows, a package on Linux.
//
// The way to a service of the phone has three steps. usbmuxd (mux.go) opens a
// connection to a port of the phone. At one of them lockdownd (lockdown.go)
// answers, which knows whether the phone trusts this computer and starts the
// services, each on a port of its own, with TLS. The services speak property
// lists or, for files, AFC (afc.go).
//
// The package does not pair with the phone: usbmuxd does that when the phone
// is connected and the user accepts it. It never asks for an Apple account.
// No error holds the ID of a phone or anything of its pair record.
package iphone

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// The waits; tests shorten them.
var (
	answerWait  = 20 * time.Second // for the phone's answer to a request
	installWait = 90 * time.Second // for news of an installation
	listWait    = 5 * time.Second  // for the name of a phone in a list
	cleanWait   = 10 * time.Second // for the removal of the .ipa
)

// ErrNoPhone is that no phone is connected by cable.
var ErrNoPhone = errors.New("no iPhone is connected: connect one by cable, unlock it, and tap Trust if it asks whether to trust this computer")

var errClosed = errors.New("the connection with the phone was closed")

// Phone is a phone connected by cable.
type Phone struct {
	UDID    string // its ID, for Connect
	Name    string // the one its owner gave it, "Ana's iPhone"
	Model   string // Apple's code of the model, "iPhone16,1"
	Version string // of iOS, "18.2"
}

// Phones lists the phones connected by cable, not those that usbmuxd reaches
// by the network. One that does not tell its name, as it may not until it
// trusts this computer, has only its UDID. It returns ErrNoPhone if there are
// none.
func Phones(ctx context.Context) ([]Phone, error) {
	devices, err := listDevices(ctx)
	if err != nil {
		return nil, err
	}
	if len(devices) == 0 {
		return nil, ErrNoPhone
	}
	var phones []Phone
	for _, d := range devices {
		p := Phone{UDID: d.udid}
		// The phone is listed whatever it answers: Connect says what is wrong.
		func() {
			ctx, cancel := context.WithTimeout(ctx, listWait)
			defer cancel()
			l, err := openLockdown(ctx, d)
			if err != nil {
				return
			}
			defer l.close()
			// lockdownd tells the name before a session too, on most phones.
			if err := l.describe(ctx, &p); err != nil && l.startSession(ctx) == nil {
				_ = l.describe(ctx, &p)
			}
		}()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		phones = append(phones, p)
	}
	return phones, nil
}

// Conn is a phone that trusts this computer. Its methods may be called from
// several goroutines.
type Conn struct {
	phone Phone

	closed context.Context // done after Close
	close  context.CancelFunc

	// docs is the open connection to an app's Documents. Who holds the slot
	// owns it; a channel, as waiting for it obeys a context.
	docs chan documents
}

// Connect opens a trusted session with a phone.
func Connect(ctx context.Context, udid string) (*Conn, error) {
	c := &Conn{phone: Phone{UDID: normalUDID(udid)}, docs: make(chan documents, 1)}
	c.closed, c.close = context.WithCancel(context.Background())
	c.docs <- documents{}
	l, err := c.lockdown(ctx)
	if err != nil {
		c.close()
		return nil, err
	}
	defer l.close()
	if err := l.describe(ctx, &c.phone); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}

// Phone is the phone of the connection.
func (c *Conn) Phone() Phone { return c.phone }

// Close ends the connection, and what the other methods are doing with it.
func (c *Conn) Close() error {
	c.close()
	d := <-c.docs
	d.close()
	c.docs <- documents{}
	return nil
}

// until returns ctx, done also when the connection is closed.
func (c *Conn) until(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	stop := context.AfterFunc(c.closed, func() { cancel(errClosed) })
	return ctx, func() {
		stop()
		cancel(nil)
	}
}

// lockdown opens a session with lockdownd. Each service gets one of its own:
// lockdownd ends those that are idle, and an unplugged phone comes back to
// usbmuxd under another number.
func (c *Conn) lockdown(ctx context.Context) (*lockdown, error) {
	d, err := c.device(ctx)
	if err != nil {
		return nil, err
	}
	l, err := openLockdown(ctx, d)
	if err != nil {
		return nil, err
	}
	if err := l.startSession(ctx); err != nil {
		l.close()
		return nil, err
	}
	return l, nil
}

// device is the phone as usbmuxd knows it now.
func (c *Conn) device(ctx context.Context) (device, error) {
	devices, err := listDevices(ctx)
	if err != nil {
		return device{}, err
	}
	for _, d := range devices {
		if strings.EqualFold(d.udid, c.phone.UDID) {
			return d, nil
		}
	}
	if len(devices) == 0 {
		return device{}, ErrNoPhone
	}
	return device{}, errors.New("the chosen iPhone is not among the ones connected: connect it by cable and unlock it")
}

// Dial connects to a port of the phone's loopback interface, where an app may
// listen. It fails while none does.
func (c *Conn) Dial(ctx context.Context, port uint16) (net.Conn, error) {
	ctx, done := c.until(ctx)
	defer done()
	d, err := c.device(ctx)
	if err != nil {
		return nil, err
	}
	l, err := d.connect(ctx, port)
	if err != nil {
		return nil, err
	}
	return l.conn, l.conn.SetDeadline(time.Time{})
}

// service starts a service of the phone and connects to it.
func (c *Conn) service(ctx context.Context, name string) (*link, error) {
	l, err := c.lockdown(ctx)
	if err != nil {
		return nil, err
	}
	defer l.close()
	return l.startService(ctx, name)
}

// Profiles returns the provisioning profiles on the phone, each as the bytes
// of a .mobileprovision file.
func (c *Conn) Profiles(ctx context.Context) ([][]byte, error) {
	ctx, done := c.until(ctx)
	defer done()
	l, err := c.service(ctx, "com.apple.misagent")
	if err != nil {
		return nil, err
	}
	defer l.close()
	answer, err := l.ask(ctx, answerWait, dict{"MessageType": "CopyAll", "ProfileType": "Provisioning"})
	if err != nil {
		return nil, err
	}
	if status, ok := integer(answer["Status"]); !ok || status != 0 {
		return nil, fmt.Errorf("the phone did not give its provisioning profiles (status %#x): unlock it and try again", uint32(status))
	}
	var profiles [][]byte
	list, _ := answer["Payload"].([]any)
	for _, p := range list {
		if data, ok := p.([]byte); ok {
			profiles = append(profiles, data)
		}
	}
	return profiles, nil
}
