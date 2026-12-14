//go:build darwin

package cocoa

import (
	"bytes"
	"fmt"
	"image"
	"testing"
	"unsafe"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// testPDF returns a PDF of pages w × h points, page i filled with a 100 ×
// 100 square at (50, 50) of colors[i] (r g b in 0..1).
func testPDF(w, h int, colors [][3]float64) []byte {
	var b bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	b.WriteString("%PDF-1.7\n")
	n := len(colors)
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	kids := ""
	for i := range n {
		kids += fmt.Sprintf("%d 0 R ", 3+i)
	}
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids, n))
	for i := range n {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Contents %d 0 R >>", w, h, 3+n+i))
	}
	for _, c := range colors {
		s := fmt.Sprintf("%g %g %g rg 50 50 100 100 re f", c[0], c[1], c[2])
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(s), s))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return b.Bytes()
}

// TestPrintViewToPDF prints a job's view to PDF data without a panel
// (+[NSPrintOperation PDFOperationWithView:insideRect:toData:printInfo:]):
// knowsPageRange:, rectForPage: and drawRect: run as they do for a
// printer, and the output's pages hold the job's pages where they belong.
func TestPrintViewToPDF(t *testing.T) {
	newBackend(t)
	pdf := testPDF(200, 300, [][3]float64{{1, 0, 0}, {0, 0, 1}})
	onMain(func() {
		pool := darwin.PoolPush()
		defer darwin.PoolPop(pool)
		if err := setupPrint(); err != nil {
			t.Errorf("setupPrint: %v", err)
			return
		}
		r := &printRequest{job: platform.PrintJob{
			PDF: pdf, Pages: 2, PageSize: platform.PrintSize{W: 200, H: 300},
			Render: func(int, float64, *image.RGBA) error { return nil },
			Setup:  platform.PageSetup{Paper: platform.PrintSize{W: 200, H: 300}},
		}}
		defer r.release()
		if err := r.load(); err != nil {
			t.Errorf("load: %v", err)
			return
		}
		info := r.newPrintInfo()
		defer darwin.Release(info)
		if err := r.newView(info); err != nil {
			t.Errorf("newView: %v", err)
			return
		}
		t.Logf("paper of the print info: %+v, pages %d", r.page, r.pages)
		data := darwin.SendClass(darwin.GetClass("NSMutableData"), darwin.Sel("data"))
		bounds := darwin.CGRect{Size: darwin.CGSize{Width: r.page.Width, Height: r.page.Height * 2}}
		op := darwin.SendClass(darwin.GetClass("NSPrintOperation"), darwin.Sel("PDFOperationWithView:insideRect:toData:printInfo:"),
			r.view, bounds, data, info)
		if op == 0 {
			t.Error("PDFOperationWithView returned nil")
			return
		}
		darwin.Send(op, prsel.setShowsPrintPanel, false)
		darwin.Send(op, prsel.setShowsProgressPanel, false)
		if !darwin.SendBool(op, prsel.runOperation) {
			t.Error("runOperation of the PDF operation failed")
			return
		}
		out := darwin.Bytes(data)
		t.Logf("%d bytes of PDF", len(out))
		check := printRequest{job: platform.PrintJob{PDF: out, Pages: 99}}
		if err := check.load(); err != nil {
			t.Errorf("reading the output: %v", err)
			return
		}
		defer darwin.CGPDFDocumentRelease(check.doc)
		if check.pages != 2 {
			t.Errorf("the output has %d pages, want 2", check.pages)
		}
		for i, want := range [][3]uint8{{255, 0, 0}, {0, 0, 255}} {
			got := pixelOf(darwin.CGPDFDocumentGetPage(check.doc, uint(i+1)), 200, 300, 100, 100)
			t.Logf("page %d at (100, 100): %v", i+1, got)
			if d := int(got[0]) - int(want[0]) + int(got[2]) - int(want[2]); d > 8 || d < -8 || got[3] != 255 {
				t.Errorf("page %d at (100, 100) is %v, want %v (the page's square)", i+1, got, want)
			}
			if c := pixelOf(darwin.CGPDFDocumentGetPage(check.doc, uint(i+1)), 200, 300, 20, 20); c[3] != 0 && (c[0] < 240 || c[2] < 240) {
				t.Errorf("page %d at (20, 20) is %v, want blank", i+1, c)
			}
		}
	})
}

// pixelOf draws page into a w × h bitmap and returns its pixel at (x, y)
// in PDF coordinates (from the bottom).
func pixelOf(page uintptr, w, h, x, y int) [4]uint8 {
	if page == 0 {
		return [4]uint8{}
	}
	space := darwin.CGColorSpaceCreateWithName(darwin.CGColorSpaceSRGB)
	defer darwin.CGColorSpaceRelease(space)
	ctx := darwin.CGBitmapContextCreate(nil, w, h, 8, 4*w, space, darwin.CGImageAlphaPremultipliedLast)
	defer darwin.CGContextRelease(ctx)
	darwin.CGContextDrawPDFPage(ctx, page)
	pix := unsafe.Slice((*uint8)(darwin.CGBitmapContextGetData(ctx)), 4*w*h)
	o := 4 * ((h-1-y)*w + x)
	return [4]uint8{pix[o], pix[o+1], pix[o+2], pix[o+3]}
}
