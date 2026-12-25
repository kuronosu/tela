package iphone

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// staging is the folder from which the phone installs packages.
const staging = "PublicStaging"

// bundleIDs are the IDs that Apple allows, and the underscore that it lets
// pass. The ID is part of a path on the phone.
var bundleIDs = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

// Install puts the .ipa on the phone and installs it over the app with its
// ID, which keeps the app's data. progress is called with 0 to 100 and a word
// of what it does; it may be nil. An installation of which the phone says
// nothing for 90 seconds is an error. The .ipa does not stay on the phone.
func (c *Conn) Install(ctx context.Context, ipaPath, bundleID string, progress func(percent int, what string)) error {
	if !bundleIDs.MatchString(bundleID) {
		return fmt.Errorf("%q is not the ID of an app: use letters, digits, hyphens and periods, as in com.example.app", bundleID)
	}
	ipa, err := os.Open(ipaPath)
	if err != nil {
		return err
	}
	defer ipa.Close()
	st, err := ipa.Stat()
	if err != nil {
		return err
	}
	ctx, done := c.until(ctx)
	defer done()
	last := -1
	report := func(percent int, what string) {
		// The phone starts again from a lower number at times.
		if percent = min(max(percent, last), 100); progress != nil && percent != last {
			progress(percent, what)
		}
		last = percent
	}

	// The new version may have its files in another folder, where the
	// connection of ReadDocument does not look.
	if err := c.forgetDocuments(ctx); err != nil {
		return err
	}
	defer func() { _ = c.forgetDocuments(context.WithoutCancel(ctx)) }()

	conn, err := c.service(ctx, "com.apple.afc")
	if err != nil {
		return err
	}
	files := &afc{link: conn}
	defer func() { files.close() }()
	// One name for each app: what an unplugged phone kept is written over
	// the next time.
	path := staging + "/tela-" + bundleID + ".ipa"
	defer func() {
		// Also after ctx ended. If it fails there is nothing else to do.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanWait)
		defer cancel()
		if files.dead {
			conn, err := c.service(ctx, "com.apple.afc")
			if err != nil {
				return
			}
			files = &afc{link: conn}
		}
		_, _ = files.do(ctx, afcRemove, afcPath(path), nil)
	}()
	report(0, "copying")
	if err := files.upload(ctx, ipa, st.Size(), path, func(sent int64) {
		report(int(50*sent/max(st.Size(), 1)), "copying")
	}); err != nil {
		return err
	}
	return c.upgrade(ctx, path, bundleID, func(percent int) { report(50+percent/2, "installing") })
}

// upload copies a file to the phone.
func (a *afc) upload(ctx context.Context, from io.Reader, size int64, path string, sent func(int64)) error {
	if _, err := a.do(ctx, afcFileInfo, afcPath(staging), nil); errors.Is(err, afcNotFound) {
		if _, err := a.do(ctx, afcMakeDir, afcPath(staging), nil); err != nil && !errors.Is(err, afcExists) {
			return err
		}
	} else if err != nil {
		return err
	}
	handle, err := a.open(ctx, path, afcWriteOnly)
	if err != nil {
		return err
	}
	chunk := make([]byte, min(max(size, 1), afcChunk))
	for total := int64(0); ; {
		n, readErr := io.ReadFull(from, chunk)
		if n > 0 {
			if _, err := a.do(ctx, afcWrite, words(handle), chunk[:n]); err != nil {
				return err
			}
			total += int64(n)
			sent(total)
		}
		if readErr == io.EOF || readErr == io.ErrUnexpectedEOF {
			return a.closeFile(ctx, handle)
		}
		if readErr != nil {
			return readErr
		}
	}
}

// upgrade installs a package that is on the phone. Upgrade is also for an app
// that is not there yet.
func (c *Conn) upgrade(ctx context.Context, path, bundleID string, progress func(percent int)) error {
	l, err := c.service(ctx, "com.apple.mobile.installation_proxy")
	if err != nil {
		return err
	}
	defer l.close()
	status, err := l.ask(ctx, installWait, dict{
		"Command":       "Upgrade",
		"PackagePath":   path,
		"ClientOptions": dict{"CFBundleIdentifier": bundleID},
	})
	for {
		var silent silentError
		if errors.As(err, &silent) {
			return fmt.Errorf("the phone said nothing about the installation for %v, which happens at times: close the app there if it is open, unlock the phone and try again (if it goes on, restart it)", silent.waited)
		}
		if err != nil {
			return err
		}
		if name, ok := status["Error"]; ok {
			return c.installError(text(name), text(status["ErrorDescription"]), bundleID)
		}
		if percent, ok := integer(status["PercentComplete"]); ok {
			progress(int(min(max(percent, 0), 100)))
		}
		if text(status["Status"]) == "Complete" {
			progress(100)
			return nil
		}
		err = l.within(ctx, installWait, func() (err error) {
			status, err = l.receive()
			return err
		})
	}
}

// installError explains why the phone did not take the app. What the phone
// says is always in it: the names are many and change, and the description
// tells the cases of one apart.
func (c *Conn) installError(name, description, bundleID string) error {
	said := name
	if description != "" {
		said += ": " + description
	}
	said = strings.ReplaceAll(said, c.phone.UDID, "(its ID)")
	var why string
	switch name {
	case "ApplicationVerificationFailed":
		why = "the phone did not accept the signature of the app: sign it with a provisioning profile that has not expired and that names this phone and the ID " + bundleID
	case "MismatchedApplicationIdentifierEntitlement":
		why = "the phone has " + bundleID + " signed by another team, and iOS updates an app only with the signature of the same one: sign it with that team, or delete the app from the phone, which deletes its data"
	case "DeviceOSVersionTooLow":
		why = "the iOS of the phone is older than the app needs: update the phone"
		if c.phone.Version != "" {
			why = "the phone has iOS " + c.phone.Version + ", older than the app needs: update the phone"
		}
	case "DeviceFamilyNotSupported":
		why = "the app is not for this kind of device: use an iPhone"
	case "IncorrectArchitecture":
		why = "the app is not built for the phone's processor: build it for ios/arm64, not for the simulator"
	case "InstallProhibited":
		why = "the phone does not allow installing apps: allow it in Settings > Screen Time > Content & Privacy Restrictions, or ask who manages the phone"
	case "PackageInspectionFailed", "PackageExtractionFailed", "MissingBundleExecutable", "MissingBundleIdentifier", "MissingBundleVersion":
		why = "the .ipa is not complete: build it again"
	default:
		why = "the phone could not install the app: unlock it and try again"
	}
	return fmt.Errorf("%s\nthe phone says: %s", why, said)
}
