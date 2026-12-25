package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/kuronosu/tela/cmd/tela/internal/ipa"
	"github.com/kuronosu/tela/cmd/tela/internal/iphone"
	"github.com/kuronosu/tela/internal/devloop"
)

// An iPhone for tela run and tela dev (ADR-420): they install by cable what they
// sign, and show the app's log. The user opens it: since iOS 17 a computer does
// that through a tunnel of Apple's to its debugging services, which tela does
// not speak.

const (
	iosLog      = "tela.log"
	iosLogPoll  = 500 * time.Millisecond
	iosLogFails = 6 // looks in a row without an answer before giving up
)

// pickPhone is the one of phones, which are some, that -device names, by its
// UDID or its name, or the only one.
func pickPhone(phones []iphone.Phone, device string) (iphone.Phone, error) {
	var names []string
	for _, p := range phones {
		if device != "" && (strings.EqualFold(p.UDID, device) || p.Name == device) {
			return p, nil
		}
		names = append(names, fmt.Sprintf("\t%s  %s", p.UDID, p.Name))
	}
	switch {
	case device != "":
		return iphone.Phone{}, fmt.Errorf("no iPhone with the name or the UDID %q; connected:\n%s", device, strings.Join(names, "\n"))
	case len(phones) > 1:
		return iphone.Phone{}, fmt.Errorf("several iPhones; choose one with -device NAME or UDID:\n%s", strings.Join(names, "\n"))
	}
	return phones[0], nil
}

// allows reports whether an app signed with the profile runs on the phone.
func allows(p *ipa.Profile, phone iphone.Phone) bool {
	return p.AllDevices || slices.ContainsFunc(p.Devices, func(udid string) bool { return strings.EqualFold(udid, phone.UDID) })
}

// pickIdentity finds among the profiles that a phone has the one to sign
// bundleID with: for the key and the phone, not expired, the one that lasts
// longest.
func pickIdentity(key []byte, profiles [][]byte, bundleID string, phone iphone.Phone, now time.Time) (*ipa.Identity, error) {
	var best *ipa.Identity
	var until time.Time
	var others []string
	for _, data := range profiles {
		p, err := ipa.ReadProfile(data)
		if err != nil || !p.Expires.After(now) || !allows(p, phone) {
			continue
		}
		id, err := ipa.NewIdentity(key, data)
		if err != nil {
			continue // of another key
		}
		if !p.Covers(bundleID) {
			if !slices.Contains(others, p.AppID) {
				others = append(others, p.AppID)
			}
		} else if best == nil || p.Expires.After(until) {
			best, until = id, p.Expires
		}
	}
	if best != nil {
		return best, nil
	}
	if len(others) > 0 {
		return nil, fmt.Errorf("the iPhone has no provisioning profile for %s, but for your key it has these: %s; pass one with -id, or give the profile of the app with -profile", bundleID, strings.Join(others, ", "))
	}
	return nil, errors.New("the iPhone has no provisioning profile for your key that is still valid; give one with -profile")
}

// iosLogs is what following the log needs of a phone (iphone.Conn).
type iosLogs interface {
	ReadDocument(ctx context.Context, bundleID, name string, offset int64) (data []byte, size int64, created time.Time, err error)
}

// followLog copies the log of the app to out until ctx ends. Each time the app
// is opened it makes another log; the one made at old was there before the
// install, and is not shown.
func followLog(ctx context.Context, phone iosLogs, bundleID string, old time.Time, poll time.Duration, out io.Writer) error {
	shown, offset, fails := old, int64(0), 0
	for {
		data, size, created, err := phone.ReadDocument(ctx, bundleID, iosLog, offset)
		switch {
		case ctx.Err() != nil:
			return nil
		case errors.Is(err, os.ErrNotExist): // not opened yet
			fails = 0
		case err != nil:
			if fails++; fails >= iosLogFails {
				return fmt.Errorf("the log of the app ended: %w", err)
			}
		case created.Equal(shown) && shown.Equal(old):
			fails, offset = 0, size // to ask for nothing of it
		case !created.Equal(shown):
			// The app was opened: its log from the start.
			fails, shown = 0, created
			if offset != 0 {
				offset = 0
				continue
			}
			fallthrough
		default:
			fails = 0
			if _, err := out.Write(data); err != nil {
				return err
			}
			offset += int64(len(data))
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
	}
}

// iosTarget is an iPhone as a phoneDevice.
type iosTarget struct {
	phone iphone.Phone
	conn  *iphone.Conn
	key   []byte        // of -key, nil without it
	id    *ipa.Identity // of -key and -profile, nil without them
	// old is when the log of the app that was there before the last install
	// was made: the app's next start replaces it.
	old time.Time
}

func connectIOS(ctx context.Context, opts buildOptions) (*iosTarget, error) {
	phones, err := iphone.Phones(ctx)
	if err != nil {
		return nil, err
	}
	t := &iosTarget{}
	if t.phone, err = pickPhone(phones, opts.Device); err != nil {
		return nil, err
	}
	if opts.Key != "" {
		if t.key, err = os.ReadFile(opts.Key); err != nil {
			return nil, err
		}
	}
	if opts.Profile != "" {
		data, err := os.ReadFile(opts.Profile)
		if err != nil {
			return nil, err
		}
		if t.id, err = ipa.NewIdentity(t.key, data); err != nil {
			return nil, err
		}
		if !allows(t.id.Profile, t.phone) {
			return nil, fmt.Errorf("the provisioning profile %q is not for %s: add its UDID, %s, to your devices in Apple's developer site and make the profile again", t.id.Profile.Name, t.phone.Name, t.phone.UDID)
		}
	}
	t.conn, err = iphone.Connect(ctx, t.phone.UDID)
	return t, err
}

func (t *iosTarget) name() string { return t.phone.Name }

func (t *iosTarget) opens() bool { return false }

func (t *iosTarget) pack(ctx context.Context, goBin string, opts buildOptions, command, work string, stderr io.Writer) (phonePackage, error) {
	none := phonePackage{}
	app, err := iosApp(ctx, goBin, opts, command, work, stderr)
	if err != nil {
		return none, err
	}
	p := phonePackage{file: filepath.Join(work, "app.ipa"), id: app.Info["CFBundleIdentifier"].(string), name: app.Name}
	if s := phoneSwitches(); len(s) > 0 {
		app.Files["tela.env"] = []byte(strings.Join(s, "\n") + "\n")
	}
	id := t.id
	if t.key != nil && id == nil {
		profiles, err := t.conn.Profiles(ctx)
		if err != nil {
			return none, err
		}
		if id, err = pickIdentity(t.key, profiles, p.id, t.phone, time.Now()); err != nil {
			return none, err
		}
	}
	dir, err := ipa.WriteApp(work, app)
	if err != nil {
		return none, err
	}
	if err := signIOS(dir, id, opts.SignCmd, stderr); err != nil {
		return none, err
	}
	return p, ipa.Zip(p.file, dir)
}

func (t *iosTarget) install(ctx context.Context, p phonePackage) error {
	var err error
	if _, _, t.old, err = t.conn.ReadDocument(ctx, p.id, iosLog, 0); err != nil {
		t.old = time.Time{}
	}
	return t.conn.Install(ctx, p.file, p.id, nil)
}

func (t *iosTarget) follow(ctx context.Context, p phonePackage, stdout io.Writer) (phoneEnd, error) {
	return phoneEnd{}, followLog(ctx, t.conn, p.id, t.old, iosLogPoll, stdout)
}

// devPort is one of those that no service has, another in each session.
func (t *iosTarget) devPort() int { return 20000 + rand.IntN(20000) }

func (t *iosTarget) dial(ctx context.Context, p devloop.Phone) (net.Conn, error) {
	return t.conn.Dial(ctx, uint16(p.Port))
}

func (t *iosTarget) close() { _ = t.conn.Close() }
