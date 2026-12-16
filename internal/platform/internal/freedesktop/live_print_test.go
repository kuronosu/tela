//go:build linux

package freedesktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"os"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// TestLivePrint asks the session's real print portal for its dialog, with
// a one-page A4 PDF, and waits two minutes for the person at the desktop
// to print it (to a file printer will do) or cancel. Either answer passes;
// an error fails. It needs an attended desktop with a portal print backend
// (xdg-desktop-portal-gtk or -gnome, -kde), so it runs with TELA_LIVE=1
// only, and skips where the portal has no Print interface.
func TestLivePrint(t *testing.T) {
	if os.Getenv("TELA_LIVE") != "1" {
		t.Skip("set TELA_LIVE=1 to show the real print dialog (it needs someone to answer it)")
	}
	h := newHarness(t, "")
	var (
		answered bool
		result   platform.PrintResult
		printErr error
	)
	err := h.d.Print(platform.PrintJob{
		Title: "tela live print", PDF: livePDF(), Pages: 1,
		PageSize: platform.PrintSize{W: 595.28, H: 841.89},
		Render:   func(int, float64, *image.RGBA) error { return errors.New("the portal prints the PDF") },
	}, func(r platform.PrintResult, err error) {
		answered, result, printErr = true, r, err
	})
	if errors.Is(err, platform.ErrUnsupported) {
		t.Skipf("no print portal: %v", err)
	}
	if err != nil {
		t.Fatalf("Print: %v", err)
	}
	t.Log("the print dialog should be open: print the page or cancel")
	deadline := time.After(2 * time.Minute)
	for !answered {
		select {
		case <-h.wake:
		case <-deadline:
			t.Fatal("nobody answered the print dialog within two minutes")
		}
		h.d.Dispatch()
		posted := h.posted
		h.posted = nil
		for _, fn := range posted {
			fn()
		}
	}
	if printErr != nil {
		t.Fatalf("Print answered an error: %v", printErr)
	}
	t.Logf("Print answered %+v", result)
	if result.Printed && (result.Setup.Paper.Empty() || result.Setup.Orientation == platform.OrientationAuto) {
		t.Logf("the portal returned no page setup")
	}
}

// livePDF is a one-page A4 PDF with a dark square at the top left.
func livePDF() []byte {
	var b bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	b.WriteString("%PDF-1.7\n")
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj("<< /Type /Pages /Kids [3 0 R] /Count 1 >>")
	obj("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595.28 841.89] /Contents 4 0 R >>")
	const content = "0.2 0.2 0.6 rg 72 698 72 72 re f"
	obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content))
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return b.Bytes()
}
