//go:build linux

package freedesktop

import (
	"errors"
	"image"
	"math"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/platform"
)

// printCall is a call to the fake Print interface.
type printCall struct {
	Method    string
	Parent    string
	Title     string
	Settings  map[string]dbus.Variant // PreparePrint
	PageSetup map[string]dbus.Variant // PreparePrint
	Document  []byte                  // Print: what the descriptor held
	Options   map[string]dbus.Variant
}

// fakePrint is org.freedesktop.portal.Print on the fake portal: each
// method records its call and answers through respond (code and
// results), 20 ms after its reply.
type fakePrint struct {
	p       *fakePortal
	calls   chan printCall
	respond func(printCall) (uint32, map[string]dbus.Variant)
}

func startPrint(t *testing.T, p *fakePortal, respond func(printCall) (uint32, map[string]dbus.Variant)) *fakePrint {
	t.Helper()
	f := &fakePrint{p: p, calls: make(chan printCall, 8), respond: respond}
	answer := func(sender dbus.Sender, c printCall) dbus.ObjectPath {
		token, _ := c.Options["handle_token"].Value().(string)
		handle := requestPath(string(sender), token)
		f.calls <- c
		code, results := f.respond(c)
		if results == nil {
			results = map[string]dbus.Variant{}
		}
		go func() {
			time.Sleep(20 * time.Millisecond)
			p.conn.Emit(handle, ifaceRequest+".Response", code, results)
		}()
		return handle
	}
	if err := p.conn.ExportMethodTable(map[string]any{
		"PreparePrint": func(sender dbus.Sender, parent, title string, settings, setup, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
			return answer(sender, printCall{Method: "PreparePrint", Parent: parent, Title: title, Settings: settings, PageSetup: setup, Options: options}), nil
		},
		"Print": func(sender dbus.Sender, parent, title string, fd dbus.UnixFD, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
			var doc []byte
			buf := make([]byte, 4096)
			for off := int64(0); ; {
				n, err := unix.Pread(int(fd), buf, off)
				if n <= 0 || err != nil {
					break
				}
				doc = append(doc, buf[:n]...)
				off += int64(n)
			}
			unix.Close(int(fd))
			return answer(sender, printCall{Method: "Print", Parent: parent, Title: title, Document: doc, Options: options}), nil
		},
	}, portalPath, ifacePrint); err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.print = 2
	p.mu.Unlock()
	return f
}

func (f *fakePrint) next(t *testing.T, what string) printCall {
	t.Helper()
	select {
	case c := <-f.calls:
		return c
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
	return printCall{}
}

// testJob is a two-page A5 job.
func testJob() platform.PrintJob {
	return platform.PrintJob{
		Title:    "Invoice 7",
		PDF:      []byte("%PDF-1.7\n% two pages\n%%EOF\n"),
		Pages:    2,
		PageSize: platform.PrintSize{W: 419.53, H: 595.28},
		Render:   func(int, float64, *image.RGBA) error { return nil },
		Setup:    platform.PageSetup{Paper: platform.PrintSize{W: 595.28, H: 841.89}, Orientation: platform.OrientationLandscape},
	}
}

func TestPrintPortal(t *testing.T) {
	addr := privateBus(t)
	p := startPortal(t, addr, 4)
	letter := map[string]dbus.Variant{
		"Name": dbus.MakeVariant("na_letter"), "Width": dbus.MakeVariant(215.9), "Height": dbus.MakeVariant(279.4),
		"Orientation": dbus.MakeVariant("portrait"),
	}
	f := startPrint(t, p, func(c printCall) (uint32, map[string]dbus.Variant) {
		if c.Method == "PreparePrint" {
			return 0, map[string]dbus.Variant{
				"settings":   dbus.MakeVariant(map[string]dbus.Variant{"n-copies": dbus.MakeVariant("2")}),
				"page-setup": dbus.MakeVariant(letter),
				"token":      dbus.MakeVariant(uint32(41)),
			}
		}
		return 0, nil
	})
	h := newHarness(t, addr)
	job := testJob()
	job.Parent = fakeWindow{}
	var (
		got      platform.PrintResult
		gotErr   error
		answered bool
	)
	if err := h.d.Print(job, func(r platform.PrintResult, err error) { got, gotErr, answered = r, err, true }); err != nil {
		t.Fatal(err)
	}
	prep := f.next(t, "PreparePrint")
	if prep.Parent != "x11:2a" || prep.Title != "Invoice 7" {
		t.Errorf("PreparePrint %+v", prep)
	}
	if v, _ := prep.Options["modal"].Value().(bool); !v {
		t.Error("PreparePrint is not modal with a parent")
	}
	if name, _ := prep.PageSetup["Name"].Value().(string); name != "iso_a4" {
		t.Errorf("page_setup Name %q, want iso_a4", name)
	}
	if w, _ := prep.PageSetup["Width"].Value().(float64); math.Abs(w-210) > 0.01 {
		t.Errorf("page_setup Width %v mm, want 210", w)
	}
	if o, _ := prep.PageSetup["Orientation"].Value().(string); o != "landscape" {
		t.Errorf("page_setup Orientation %q, want landscape", o)
	}

	// The answer of PreparePrint sends Print from the UI thread.
	h.pump("the print answer", func() bool { return answered })
	pr := f.next(t, "Print")
	if string(pr.Document) != string(job.PDF) {
		t.Errorf("Print got the document %q, want %q", pr.Document, job.PDF)
	}
	if tok, _ := pr.Options["token"].Value().(uint32); tok != 41 || pr.Parent != "x11:2a" || pr.Title != "Invoice 7" {
		t.Errorf("Print call %+v, want token 41", pr)
	}
	if a, b := prep.Options["handle_token"].Value(), pr.Options["handle_token"].Value(); a == b {
		t.Errorf("both requests have the handle token %v", a)
	}
	want := platform.PageSetup{Paper: platform.PrintSize{W: 215.9 * platform.PointsPerMM, H: 279.4 * platform.PointsPerMM}, Orientation: platform.OrientationPortrait}
	if gotErr != nil || !got.Printed || math.Abs(got.Setup.Paper.W-want.Paper.W) > 0.01 ||
		math.Abs(got.Setup.Paper.H-want.Paper.H) > 0.01 || got.Setup.Orientation != want.Orientation {
		t.Errorf("Print answered %+v, %v; want printed with %+v", got, gotErr, want)
	}
}

func TestPrintPortalCancelAndFailure(t *testing.T) {
	addr := privateBus(t)
	p := startPortal(t, addr, 4)
	var cancel atomic.Bool
	cancel.Store(true)
	f := startPrint(t, p, func(c printCall) (uint32, map[string]dbus.Variant) {
		if c.Method == "PreparePrint" && cancel.Load() {
			return 1, nil
		}
		if c.Method == "PreparePrint" {
			return 0, map[string]dbus.Variant{"token": dbus.MakeVariant(uint32(3))}
		}
		return 2, nil
	})
	h := newHarness(t, addr)

	// Canceled in the dialog: nothing printed, no error, no setup.
	job := testJob()
	job.Setup = platform.PageSetup{}
	var (
		got      platform.PrintResult
		gotErr   error
		answered bool
	)
	if err := h.d.Print(job, func(r platform.PrintResult, err error) { got, gotErr, answered = r, err, true }); err != nil {
		t.Fatal(err)
	}
	prep := f.next(t, "PreparePrint")
	if _, ok := prep.PageSetup["Width"]; ok {
		t.Errorf("a job without a paper sent one: %v", prep.PageSetup)
	}
	if o, _ := prep.PageSetup["Orientation"].Value().(string); o != "portrait" {
		t.Errorf("an automatic orientation of tall pages is %q, want portrait", o)
	}
	if v, _ := prep.Options["modal"].Value().(bool); v {
		t.Error("PreparePrint is modal without a parent")
	}
	h.pump("the canceled answer", func() bool { return answered })
	if got != (platform.PrintResult{}) || gotErr != nil {
		t.Errorf("canceled Print = %+v, %v; want the zero result and nil", got, gotErr)
	}

	// Print fails (response 2): an error, after the dialog.
	cancel.Store(false)
	answered = false
	if err := h.d.Print(job, func(r platform.PrintResult, err error) { got, gotErr, answered = r, err, true }); err != nil {
		t.Fatal(err)
	}
	h.pump("the failed answer", func() bool { return answered })
	f.next(t, "PreparePrint")
	f.next(t, "Print")
	if got.Printed || gotErr == nil {
		t.Errorf("Print with response 2 = %+v, %v; want an error", got, gotErr)
	}
}

func TestPrintUnsupported(t *testing.T) {
	addr := privateBus(t)
	startPortal(t, addr, 4) // no Print interface
	h := newHarness(t, addr)
	if err := h.d.Print(testJob(), func(platform.PrintResult, error) { t.Error("callback called") }); !errors.Is(err, platform.ErrUnsupported) {
		t.Errorf("Print without the Print interface = %v, want ErrUnsupported", err)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Print of a job without a PDF did not panic")
			}
		}()
		job := testJob()
		job.PDF = nil
		h.d.Print(job, func(platform.PrintResult, error) {})
	}()
}

func TestPaperNames(t *testing.T) {
	for _, c := range []struct {
		w, h       float64
		name, disp string
	}{
		{210, 297, "iso_a4", "A4"},
		{210.2, 296.8, "iso_a4", "A4"},
		{215.9, 279.4, "na_letter", "US Letter"},
		{100, 150, "custom_100x150mm", "100x150mm"},
	} {
		if n, d := paperName(c.w, c.h); n != c.name || d != c.disp {
			t.Errorf("paperName(%v, %v) = %q, %q; want %q, %q", c.w, c.h, n, d, c.name, c.disp)
		}
	}
}

func TestPortalSetup(t *testing.T) {
	wmm, hmm := 210.0, 297.0
	a4 := platform.PrintSize{W: wmm * platform.PointsPerMM, H: hmm * platform.PointsPerMM}
	w, h := dbus.MakeVariant(wmm), dbus.MakeVariant(hmm)
	landscape := dbus.MakeVariant("landscape")
	for name, tc := range map[string]struct {
		v    dbus.Variant
		want platform.PageSetup
	}{
		"complete": {dbus.MakeVariant(map[string]dbus.Variant{"Width": w, "Height": h, "Orientation": landscape}),
			platform.PageSetup{Paper: a4, Orientation: platform.OrientationLandscape}},
		// A portal may leave any key out: what is there counts.
		"empty": {dbus.MakeVariant(map[string]dbus.Variant{}), platform.PageSetup{Orientation: platform.OrientationPortrait}},
		"no orientation": {dbus.MakeVariant(map[string]dbus.Variant{"Width": w, "Height": h}),
			platform.PageSetup{Paper: a4, Orientation: platform.OrientationPortrait}},
		"no height": {dbus.MakeVariant(map[string]dbus.Variant{"Width": w, "Orientation": landscape}),
			platform.PageSetup{Orientation: platform.OrientationLandscape}},
		"another type": {dbus.MakeVariant("A4"), platform.PageSetup{}},
		"missing":      {dbus.Variant{}, platform.PageSetup{}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := portalSetup(tc.v); got != tc.want {
				t.Errorf("portalSetup = %+v, want %+v", got, tc.want)
			}
		})
	}
}
