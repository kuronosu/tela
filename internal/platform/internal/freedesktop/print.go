//go:build linux

package freedesktop

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
)

// Printing (platform contract v19, ADR-327) through
// org.freedesktop.portal.Print, in two requests:
//
//  1. PreparePrint(parent, title, settings, page_setup, options) shows
//     the print dialog. Its Response (0 chosen, 1 canceled) carries the
//     settings the user chose (printer, copies, page ranges…), the page
//     setup (the paper in millimeters, portrait as named, and the
//     orientation) and a token for them.
//  2. Print(parent, title, fd, options{token}) prints the job's PDF, read
//     from a memfd, with those settings: the portal's backend (GTK's
//     GtkPrintJob, KDE's) applies copies, page ranges, scaling and the
//     orientation, as it does for any PDF it is given. Its Response 0
//     means the job was handed to the print system.
//
// The page setup goes to the dialog as GTK's GtkPageSetup serialization
// (gtk_page_setup_to_gvariant): Width and Height in millimeters, a Name
// (PWG names for the common sizes, which GTK requires to build a paper
// at all), DisplayName and Orientation ("portrait", "landscape"). With no
// paper in the job only the orientation is given and the dialog keeps
// its default paper. PreparePrint's settings are empty: the dialog
// starts from the printer's.

const ifacePrint = "org.freedesktop.portal.Print"

// Print shows the portal's print dialog, then prints job.PDF with the
// user's settings.
func (d *Desktop) Print(job platform.PrintJob, done func(platform.PrintResult, error)) error {
	platform.CheckPrintJob(job, done != nil)
	if d.isClosed() {
		return errClosed
	}
	conn, _, err := d.portal(ifacePrint)
	if err != nil {
		return err
	}
	if !conn.SupportsUnixFDs() {
		return unsupported("the D-Bus connection cannot pass file descriptors, which printing needs")
	}
	return d.prepared(job.Parent, false, func(parent, _ string) error {
		return d.preparePrint(conn, parent, job, done)
	}, func(err error) { done(platform.PrintResult{}, err) }, nil)
}

// preparePrint sends PreparePrint; its answer sends Print (UI thread).
func (d *Desktop) preparePrint(conn *dbus.Conn, parent string, job platform.PrintJob, done func(platform.PrintResult, error)) error {
	o := map[string]dbus.Variant{"modal": dbus.MakeVariant(parent != "")}
	req := &request{answer: func(code uint32, results map[string]dbus.Variant, err error) func() {
		if err != nil {
			return func() { done(platform.PrintResult{}, fmt.Errorf("freedesktop: the print dialog failed: %w", err)) }
		}
		switch code {
		case 0:
		case 1:
			return func() { done(platform.PrintResult{}, nil) }
		default:
			return func() {
				done(platform.PrintResult{}, fmt.Errorf("freedesktop: the print dialog ended without an answer (portal response %d)", code))
			}
		}
		var token uint32
		if v, ok := results["token"]; !ok || v.Store(&token) != nil {
			return func() {
				done(platform.PrintResult{}, errors.New("freedesktop: the portal's print dialog answered without a token"))
			}
		}
		setup := portalSetup(results["page-setup"])
		return func() { d.sendPrint(conn, parent, job, token, setup, done) }
	}}
	return d.sendRequest(conn, req, o, nil, ifacePrint+".PreparePrint",
		parent, job.Title, map[string]dbus.Variant{}, pageSetupVariant(job), o)
}

// sendPrint sends Print with the token of the user's settings and a
// memfd of the PDF, closed once the portal answered the call (it holds
// its own copy of the descriptor then). UI thread, from the answer of
// PreparePrint.
func (d *Desktop) sendPrint(conn *dbus.Conn, parent string, job platform.PrintJob, token uint32, setup platform.PageSetup, done func(platform.PrintResult, error)) {
	if d.isClosed() {
		return
	}
	fail := func(err error) { done(platform.PrintResult{}, err) }
	fd, err := pdfMemfd(job.PDF)
	if err != nil {
		fail(err)
		return
	}
	o := map[string]dbus.Variant{
		"modal": dbus.MakeVariant(parent != ""),
		"token": dbus.MakeVariant(token),
	}
	req := &request{answer: func(code uint32, _ map[string]dbus.Variant, err error) func() {
		switch {
		case err != nil:
			return func() { fail(fmt.Errorf("freedesktop: printing failed: %w", err)) }
		case code == 0:
			return func() { done(platform.PrintResult{Printed: true, Setup: setup}, nil) }
		case code == 1: // a backend that asks again (KDE without a token)
			return func() { done(platform.PrintResult{}, nil) }
		}
		return func() { fail(fmt.Errorf("freedesktop: printing failed (portal response %d)", code)) }
	}}
	if err := d.sendRequest(conn, req, o, func() { unix.Close(fd) }, ifacePrint+".Print",
		parent, job.Title, dbus.UnixFD(fd), o); err != nil {
		unix.Close(fd)
		fail(err)
	}
}

// pdfMemfd returns a descriptor of an anonymous file holding pdf, at
// offset 0.
func pdfMemfd(pdf []byte) (int, error) {
	fd, err := unix.MemfdCreate("tela-print.pdf", unix.MFD_CLOEXEC)
	if err != nil {
		return -1, fmt.Errorf("freedesktop: Print: memfd_create: %w", err)
	}
	for b := pdf; len(b) > 0; {
		n, err := unix.Write(fd, b)
		if err != nil {
			unix.Close(fd)
			return -1, fmt.Errorf("freedesktop: Print: writing the document: %w", err)
		}
		b = b[n:]
	}
	if _, err := unix.Seek(fd, 0, 0); err != nil {
		unix.Close(fd)
		return -1, fmt.Errorf("freedesktop: Print: %w", err)
	}
	return fd, nil
}

// namedPapers are the papers given a PWG 5101.1 name, in millimeters,
// portrait.
var namedPapers = []struct {
	name, display string
	w, h          float64
}{
	{"iso_a3", "A3", 297, 420},
	{"iso_a4", "A4", 210, 297},
	{"iso_a5", "A5", 148, 210},
	{"na_letter", "US Letter", 215.9, 279.4},
	{"na_legal", "US Legal", 215.9, 355.6},
}

// pageSetupVariant returns the page_setup argument of PreparePrint for
// job (see the comment at the top of the file).
func pageSetupVariant(job platform.PrintJob) map[string]dbus.Variant {
	o := map[string]dbus.Variant{}
	if job.InitialOrientation() == platform.OrientationLandscape {
		o["Orientation"] = dbus.MakeVariant("landscape")
	} else {
		o["Orientation"] = dbus.MakeVariant("portrait")
	}
	if job.Setup.Paper.Empty() {
		return o
	}
	w, h := job.Setup.Paper.W/platform.PointsPerMM, job.Setup.Paper.H/platform.PointsPerMM
	name, display := paperName(w, h)
	o["Name"] = dbus.MakeVariant(name)
	o["DisplayName"] = dbus.MakeVariant(display)
	o["Width"] = dbus.MakeVariant(w)
	o["Height"] = dbus.MakeVariant(h)
	return o
}

// paperName names a paper of w × h millimeters: its PWG name when it is
// a common size (within half a millimeter), else a custom one, as GTK
// names a custom paper.
func paperName(w, h float64) (name, display string) {
	for _, p := range namedPapers {
		if math.Abs(p.w-w) < 0.5 && math.Abs(p.h-h) < 0.5 {
			return p.name, p.display
		}
	}
	size := fmt.Sprintf("%.4gx%.4gmm", w, h)
	return "custom_" + size, size
}

// portalSetup reads the page-setup of PreparePrint's results: the paper
// (Width and Height in millimeters) and the orientation. Zero when it is
// missing or unreadable; without its paper or its orientation, no paper
// or portrait.
func portalSetup(v dbus.Variant) platform.PageSetup {
	var m map[string]dbus.Variant
	if v.Signature().String() == "" || v.Store(&m) != nil {
		return platform.PageSetup{}
	}
	// Store panics for the zero Variant of a key that is not there.
	read := func(key string, dst any) bool {
		v, ok := m[key]
		return ok && v.Store(dst) == nil
	}
	var s platform.PageSetup
	var w, h float64
	if read("Width", &w) && read("Height", &h) && w > 0 && h > 0 &&
		w < platform.MaxPrintPoints && h < platform.MaxPrintPoints {
		s.Paper = platform.PrintSize{W: w * platform.PointsPerMM, H: h * platform.PointsPerMM}
	}
	var o string
	if read("Orientation", &o) && strings.Contains(o, "landscape") {
		s.Orientation = platform.OrientationLandscape
	} else {
		s.Orientation = platform.OrientationPortrait
	}
	return s
}
