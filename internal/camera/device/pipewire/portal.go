//go:build linux

package pipewire

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/camera/device"
)

// The camera portal: org.freedesktop.portal.Camera of xdg-desktop-portal, which gives an
// app in a sandbox the cameras of PipeWire, and nothing else of it, if the user says yes.
const (
	portalName       = "org.freedesktop.portal.Desktop"
	portalPath       = "/org/freedesktop/portal/desktop"
	portalCamera     = "org.freedesktop.portal.Camera"
	portalRequest    = "org.freedesktop.portal.Request"
	portalPresent    = "IsCameraPresent"
	portalNotAllowed = "org.freedesktop.portal.Error.NotAllowed"

	propertiesChanged = "org.freedesktop.DBus.Properties.PropertiesChanged"
)

// starting is how long the portal may take to answer: the bus may have to start it, and
// waits as long.
const starting = 25 * time.Second

// portal is that of a session bus.
type portal struct {
	bus func() (*dbus.Conn, error)
}

// NewPortal returns the driver of the cameras that the portal gives.
func NewPortal() *Driver {
	return newPortal(func() (*dbus.Conn, error) { return dbus.ConnectSessionBus() })
}

func newPortal(bus func() (*dbus.Conn, error)) *Driver {
	d := New(nil)
	d.portal, d.allowed = &portal{bus}, make(chan struct{}, 1)
	return d
}

func (p *portal) object() (*dbus.Conn, dbus.BusObject, error) {
	c, err := p.bus()
	if err != nil {
		return nil, nil, missing(err)
	}
	return c, c.Object(portalName, portalPath), nil
}

// missing is the error of a desktop without the portal.
func missing(err error) error {
	return device.Advice{
		Err: fmt.Errorf("%w: the camera portal does not answer: %w", device.ErrUnsupported, err),
		Do:  "install xdg-desktop-portal, or give the app all devices with flatpak override --user --device=all and its ID",
	}
}

// refused is the user's no, or that of the computer's owner.
func refused() error {
	app := os.Getenv("FLATPAK_ID")
	if app == "" {
		app = "<app ID>"
	}
	return device.Advice{
		Err: fmt.Errorf("%w: the user, or a policy, said no", device.ErrPermission),
		Do:  "allow the camera in the settings of the system, or have the app ask again after flatpak permission-reset " + app,
	}
}

func portalError(err error) error {
	var e dbus.Error
	if errors.As(err, &e) && e.Name == portalNotAllowed {
		return refused()
	}
	return missing(err)
}

// present is whether there is a camera. It asks the user for nothing.
func (p *portal) present(ctx context.Context) (bool, error) {
	c, o, err := p.object()
	if err != nil {
		return false, err
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(ctx, starting)
	defer cancel()
	var v dbus.Variant
	if err := o.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, portalCamera, portalPresent).Store(&v); err != nil {
		return false, missing(err)
	}
	is, _ := v.Value().(bool)
	return is, nil
}

// ask asks the user for the cameras, who sees nothing if they answered before.
func (p *portal) ask(ctx context.Context) error {
	c, o, err := p.object()
	if err != nil {
		return err
	}
	defer c.Close()
	answers := make(chan *dbus.Signal, 8)
	c.Signal(answers)
	if err := c.AddMatchSignal(dbus.WithMatchInterface(portalRequest), dbus.WithMatchMember("Response"), dbus.WithMatchSender(portalName)); err != nil {
		return missing(err)
	}
	soon, cancel := context.WithTimeout(ctx, starting)
	defer cancel()
	// The answer may come before the path of the request does. Each connection asks once.
	var request dbus.ObjectPath
	if err := o.CallWithContext(soon, portalCamera+".AccessCamera", 0, map[string]dbus.Variant{"handle_token": dbus.MakeVariant("tela")}).Store(&request); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return portalError(err)
	}
	for {
		select {
		case s, ok := <-answers:
			if !ok {
				return missing(errors.New("the session bus ended"))
			}
			if s.Path != request || s.Name != portalRequest+".Response" {
				continue
			}
			var code uint32
			var results map[string]dbus.Variant
			if err := dbus.Store(s.Body, &code, &results); err != nil {
				return missing(err)
			}
			if code != 0 {
				return refused()
			}
			return nil
		case <-ctx.Done():
			c.Object(portalName, request).Call(portalRequest+".Close", dbus.FlagNoReplyExpected)
			return ctx.Err()
		}
	}
}

// connect connects to PipeWire, or its error is device.ErrPermission before the user
// said yes.
func (p *portal) connect(ctx context.Context) (*conn, error) {
	c, o, err := p.object()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	soon, cancel := context.WithTimeout(ctx, starting)
	defer cancel()
	var fd dbus.UnixFD
	if err := o.CallWithContext(soon, portalCamera+".OpenPipeWireRemote", 0, map[string]dbus.Variant{}).Store(&fd); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, portalError(err)
	}
	f := os.NewFile(uintptr(fd), "the PipeWire of the portal")
	nc, err := net.FileConn(f)
	f.Close()
	if err != nil {
		return nil, missing(err)
	}
	u, ok := nc.(*net.UnixConn)
	if !ok {
		nc.Close()
		return nil, missing(errors.New("it gives no socket"))
	}
	return newConn(u, about()), nil
}

// watch calls changed when the first camera comes or the last one goes, until ctx is
// done.
func (p *portal) watch(ctx context.Context, changed func()) {
	c, err := p.bus()
	if err != nil {
		return
	}
	defer c.Close()
	signals := make(chan *dbus.Signal, 8)
	c.Signal(signals)
	if c.AddMatchSignal(dbus.WithMatchObjectPath(portalPath), dbus.WithMatchInterface("org.freedesktop.DBus.Properties"), dbus.WithMatchMember("PropertiesChanged"), dbus.WithMatchArg(0, portalCamera)) != nil {
		return
	}
	for {
		select {
		case s, ok := <-signals:
			if !ok {
				return
			}
			if s.Name == propertiesChanged && len(s.Body) > 0 && s.Body[0] == portalCamera {
				changed()
			}
		case <-ctx.Done():
			return
		}
	}
}
