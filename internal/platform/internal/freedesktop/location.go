//go:build linux

package freedesktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// The device's position (ADR-371) through org.freedesktop.portal.Location,
// which gets it from GeoClue.
//
// Each request has a connection and a goroutine of its own, and closing the
// connection ends its session, as the portal does with those of a peer that
// leaves. The portal asks the user only for a sandboxed app: one that is not,
// it lets know the position without a question. It answers Start with 1 when
// the user refused, now or before, and with 2 when GeoClue is not there or does
// not start; a system whose administrator turned the location off refuses
// CreateSession (NotAllowed).

const ifaceLocation = "org.freedesktop.portal.Location"

// The portal's accuracy levels asked for. Neighborhood is the one below the
// exact ones that still tells what is around.
const (
	accuracyNeighborhood = uint32(3)
	accuracyExact        = uint32(5)
)

var _ platform.Locator = (*Desktop)(nil)

// FollowLocation: see platform.Locator.
func (d *Desktop) FollowLocation(precise bool, f func(platform.Location, error)) (stop func()) {
	if d.isClosed() {
		f(platform.Location{}, errClosed)
		return func() {}
	}
	ctx, cancel := context.WithCancel(d.life)
	// The UI thread knows the window that the question goes over.
	d.push(item{fn: func() {
		var w platform.Window
		if d.opts.Focused != nil {
			w = d.opts.Focused()
		}
		d.prepare(w, false, func(parent, _ string) {
			go func() {
				defer cancel()
				if err := d.followLocation(ctx, precise, parent, f); err != nil && ctx.Err() == nil {
					f(platform.Location{}, err)
				}
			}()
		})
	}})
	return cancel
}

// followLocation gives f the positions until ctx is done, or returns why there
// are no more.
func (d *Desktop) followLocation(ctx context.Context, precise bool, parent string, f func(platform.Location, error)) error {
	conn, err := d.dial()
	if err != nil {
		return err
	}
	defer conn.Close()
	var activatable map[string]bool
	var versions map[string]uint32
	if _, err := portalVersion(conn, ifaceLocation, &activatable, &versions); err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 64)
	conn.Signal(signals)
	for _, m := range [][]dbus.MatchOption{
		{dbus.WithMatchInterface(ifaceRequest), dbus.WithMatchMember("Response")},
		{dbus.WithMatchObjectPath(portalPath), dbus.WithMatchInterface(ifaceLocation)},
		{dbus.WithMatchInterface(ifaceSession), dbus.WithMatchMember("Closed")},
	} {
		if err := addMatch(conn, m...); err != nil {
			return locationFailed("cannot subscribe to the portal's signals", err)
		}
	}

	call := func(method string, args ...any) (path dbus.ObjectPath, err error) {
		ctx, cancel := context.WithTimeout(ctx, callTimeout)
		defer cancel()
		err = conn.Object(portalName, portalPath).CallWithContext(ctx, ifaceLocation+"."+method, 0, args...).Store(&path)
		var de dbus.Error
		switch {
		case errors.As(err, &de) && de.Name == "org.freedesktop.portal.Error.NotAllowed":
			err = fmt.Errorf("freedesktop: %w: the system's location services are off", platform.ErrLocationDenied)
		case err != nil:
			err = locationFailed(method+" failed", err)
		}
		return path, err
	}
	accuracy := accuracyNeighborhood
	if precise {
		accuracy = accuracyExact
	}
	session, err := call("CreateSession", map[string]dbus.Variant{
		"session_handle_token": dbus.MakeVariant("tela_location"),
		"accuracy":             dbus.MakeVariant(accuracy),
	})
	if err != nil {
		return err
	}
	request, err := call("Start", session, parent, map[string]dbus.Variant{"handle_token": dbus.MakeVariant("tela_location_start")})
	if err != nil {
		return err
	}
	for {
		var s *dbus.Signal
		select {
		case <-ctx.Done():
			return nil
		case s = <-signals:
		}
		switch {
		case s == nil:
			return fmt.Errorf("freedesktop: %w: the D-Bus connection closed", platform.ErrLocationUnavailable)
		case s.Name == ifaceRequest+".Response" && s.Path == request:
			var code uint32
			var results map[string]dbus.Variant
			if dbus.Store(s.Body, &code, &results) != nil {
				code = 2
			}
			switch code {
			case 0:
			case 1:
				return fmt.Errorf("freedesktop: %w", platform.ErrLocationDenied)
			default:
				return fmt.Errorf("freedesktop: %w: the portal could not start GeoClue, the location service (response %d)", platform.ErrLocationUnavailable, code)
			}
		case s.Name == ifaceLocation+".LocationUpdated":
			var of dbus.ObjectPath
			var values map[string]dbus.Variant
			if dbus.Store(s.Body, &of, &values) != nil || of != session {
				continue
			}
			l, err := platform.CheckLocationAnswer(portalLocation(values))
			if ctx.Err() == nil {
				f(l, err)
			}
		case s.Name == ifaceSession+".Closed" && s.Path == session:
			return fmt.Errorf("freedesktop: %w: the portal ended the session", platform.ErrLocationUnavailable)
		}
	}
}

func locationFailed(what string, err error) error {
	return fmt.Errorf("freedesktop: %w: %s: %v", platform.ErrLocationUnavailable, what, err)
}

// portalLocation reads the values of LocationUpdated, which are the properties
// of GeoClue's Location: an unknown altitude is the least float64, an unknown
// speed or heading is negative.
func portalLocation(values map[string]dbus.Variant) platform.Location {
	number := func(name string) float64 {
		if v, ok := values[name].Value().(float64); ok {
			return v
		}
		return math.NaN()
	}
	l := platform.Location{Latitude: number("Latitude"), Longitude: number("Longitude"), Accuracy: number("Accuracy"),
		Altitude: number("Altitude"), Heading: number("Heading"), Speed: number("Speed")}
	l.HasAltitude = l.Altitude > -math.MaxFloat64
	l.HasHeading, l.HasSpeed = l.Heading >= 0, l.Speed >= 0
	var at struct{ Seconds, Micros uint64 }
	if v, ok := values["Timestamp"]; ok && v.Store(&at) == nil && at.Seconds < 1<<40 && at.Micros < 1e6 {
		l.Time = time.Unix(int64(at.Seconds), int64(at.Micros)*1000)
	} else {
		l.Time = time.Now()
	}
	return l
}
