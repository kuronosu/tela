package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/kuronosu/tela/cmd/tela/internal/ipa"
	"github.com/kuronosu/tela/cmd/tela/internal/iphone"
)

// tela run -ios (ADR-420): build, sign, install by cable, and show the app's
// log. The user opens it: since iOS 17 a computer does that through a tunnel of
// Apple's to its debugging services, which tela does not speak.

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

// runIOS implements tela run -ios.
func runIOS(goBin string, opts buildOptions, stdout, stderr io.Writer) (int, error) {
	if err := checkIOSFlags(&opts, "run"); err != nil {
		return 1, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	phones, err := iphone.Phones(ctx)
	if err != nil {
		return 1, err
	}
	phone, err := pickPhone(phones, opts.Device)
	if err != nil {
		return 1, err
	}
	conn, err := iphone.Connect(ctx, phone.UDID)
	if err != nil {
		return 1, err
	}
	defer conn.Close()
	// Before the build, which takes longer.
	var key []byte
	var id *ipa.Identity
	if opts.Key != "" {
		if key, err = os.ReadFile(opts.Key); err != nil {
			return 1, err
		}
	}
	if opts.Profile != "" {
		data, err := os.ReadFile(opts.Profile)
		if err != nil {
			return 1, err
		}
		if id, err = ipa.NewIdentity(key, data); err != nil {
			return 1, err
		}
		if !allows(id.Profile, phone) {
			return 1, fmt.Errorf("the provisioning profile %q is not for %s: add its UDID, %s, to your devices in Apple's developer site and make the profile again", id.Profile.Name, phone.Name, phone.UDID)
		}
	}

	work, err := os.MkdirTemp("", "tela-ios-")
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(work)
	app, err := iosApp(goBin, opts, "run", work, stderr)
	if err != nil {
		return 1, err
	}
	bundleID := app.Info["CFBundleIdentifier"].(string)
	if s := phoneSwitches(); len(s) > 0 {
		app.Files["tela.env"] = []byte(strings.Join(s, "\n") + "\n")
	}
	if key != nil && id == nil {
		profiles, err := conn.Profiles(ctx)
		if err != nil {
			return 1, err
		}
		if id, err = pickIdentity(key, profiles, bundleID, phone, time.Now()); err != nil {
			return 1, err
		}
	}
	dir, err := ipa.WriteApp(work, app)
	if err != nil {
		return 1, err
	}
	if err := signIOS(dir, id, opts.SignCmd, stderr); err != nil {
		return 1, err
	}
	file := filepath.Join(work, "app.ipa")
	if err := ipa.Zip(file, dir); err != nil {
		return 1, err
	}

	// The log of the app that was there, which its next start replaces.
	_, _, old, err := conn.ReadDocument(ctx, bundleID, iosLog, 0)
	if err != nil {
		old = time.Time{}
	}
	fmt.Fprintf(stderr, "installing %s on %s\n", app.Name, phone.Name)
	if err := conn.Install(ctx, file, bundleID, nil); err != nil {
		return 1, err
	}
	fmt.Fprintf(stderr, "installed: open %s on the iPhone, and its log comes here; Ctrl+C ends the log, not the app\n", app.Name)
	if err := followLog(ctx, conn, bundleID, old, iosLogPoll, stdout); err != nil {
		return 1, err
	}
	return 0, nil
}
