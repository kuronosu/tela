package remote

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// Printing (platform contract v19, protocol 21, ADR-327).
//
// Desktop.Print is a dialog like the file dialogs: the child sends the
// job (title, PDF, pages, page size, initial setup, parent) as dPrint and
// the host shows its backend's print dialog; the answer (the
// PrintResult) comes back as a kindDesktopDone. The job's Render stays in
// the child: the host's job renders by asking the child with a control
// request of kindPrintPage (token, page, dpi, the band), which the child
// serves off its UI thread, as the contract calls Render, and answers
// with the band's pixels. Bands larger than maxPrintChunk are asked for
// in slices of rows, so that a reply fits a frame. A child that goes away
// while its job prints fails the job (the host's backend gets the error
// from Render). Print dialogs are not taken over by a reload's next build
// (ADR-310's start dialogs): each Print shows a dialog.

// kindPrintPage is the host's request for a band of a page.
const kindPrintPage = "tela.remote.print.page"

// maxPrintChunk bounds the pixels of one kindPrintPage reply (a
// variable for the tests of slicing).
var maxPrintChunk = 32 << 20

// printPageTimeout bounds the wait for one band from the child.
const printPageTimeout = 2 * time.Minute

// --- child side ---

// Print asks the host's backend for its print dialog.
func (d childDesktop) Print(job platform.PrintJob, done func(platform.PrintResult, error)) error {
	platform.CheckPrintJob(job, done != nil)
	b := d.b
	id := d.windowID(job.Parent)
	b.mu.Lock()
	b.nextDialog++
	token := b.nextDialog
	b.dialogs[token] = func(r *dec, err error) {
		b.mu.Lock()
		delete(b.printJobs, token)
		b.mu.Unlock()
		if err != nil {
			done(platform.PrintResult{}, err)
			return
		}
		res := r.printResult()
		if err := r.end(); err != nil {
			done(platform.PrintResult{}, err)
			return
		}
		done(res, nil)
	}
	if b.printJobs == nil {
		b.printJobs = map[uint32]platform.PrintJob{}
	}
	b.printJobs[token] = job
	b.mu.Unlock()
	if _, err := d.call(dPrint, token, func(e *enc) { e.printJob(job, id) }); err != nil {
		b.mu.Lock()
		delete(b.dialogs, token)
		delete(b.printJobs, token)
		b.mu.Unlock()
		return err
	}
	return nil
}

// renderPrintPage serves the host's kindPrintPage request on a goroutine
// of its own: the band of the page of the job token, rendered by the
// job's Render into an opaque white image.
func (b *Backend) renderPrintPage(in incoming) {
	d := &dec{b: in.payload}
	token, page, dpi := d.u32(), int(d.u32()), d.f64()
	band := image.Rect(int(int32(d.u32())), int(int32(d.u32())), int(int32(d.u32())), int(int32(d.u32())))
	err := d.end()
	b.mu.Lock()
	job, ok := b.printJobs[token]
	b.mu.Unlock()
	switch {
	case err != nil:
	case !ok:
		err = errors.New("remote: no such print job (it ended)")
	default:
		err = checkPrintBand(job, page, dpi, band)
	}
	if err != nil {
		b.ctl.reply(in.id, nil, err)
		return
	}
	dst := platform.NewPrintBand(band)
	if perr := try(func() { err = job.Render(page, dpi, dst) }); perr != nil {
		err = fmt.Errorf("remote: the print job's Render panicked: %v", perr)
	}
	if err != nil {
		b.ctl.reply(in.id, nil, err)
		return
	}
	b.ctl.reply(in.id, dst.Pix, nil)
}

// checkPrintBand checks a band request of the host: a page of the job, a
// positive finite dpi, a band inside the page and within maxPrintChunk.
func checkPrintBand(job platform.PrintJob, page int, dpi float64, band image.Rectangle) error {
	switch {
	case page < 0 || page >= job.Pages:
		return fmt.Errorf("remote: print page %d of a job of %d", page, job.Pages)
	case !(dpi > 0 && dpi <= 10000) || math.IsInf(dpi, 0):
		return fmt.Errorf("remote: print resolution %v dpi", dpi)
	case band.Empty() || !band.In(image.Rectangle{Max: platform.PagePixels(job.PageSize, dpi)}):
		return fmt.Errorf("remote: print band %v outside the page", band)
	case band.Dx()*band.Dy()*4 > maxPrintChunk:
		return fmt.Errorf("remote: print band %v is larger than one reply", band)
	}
	return nil
}

// --- host side ---

// servePrint shows the host backend's print dialog for c's job.
func (h *Host) servePrint(c *Child, token uint32, d *dec, call func(func() error) error, answer func(error, func(*enc))) error {
	job, parent := d.printJob()
	if err := d.end(); err != nil {
		return err
	}
	if c.state == stateDetached {
		return errReplaced
	}
	job.Parent = h.parentOf(c, parent)
	job.Render = func(page int, dpi float64, dst *image.RGBA) error {
		return c.printBand(token, page, dpi, dst)
	}
	if perr := try(func() { platform.CheckPrintJob(job, true) }); perr != nil {
		return perr // a corrupt peer: the child checked its job
	}
	return call(func() error {
		return h.b.Desktop().Print(job, func(r platform.PrintResult, err error) {
			answer(err, func(e *enc) { e.printResult(r) })
		})
	})
}

// printBand asks the child for the band dst of a page, in slices of rows
// of at most maxPrintChunk bytes, and copies them into dst. Any
// goroutine (the backend's Render caller).
func (c *Child) printBand(token uint32, page int, dpi float64, dst *image.RGBA) error {
	r := dst.Rect
	if r.Empty() {
		return nil
	}
	rows := max(1, maxPrintChunk/(4*r.Dx()))
	for y := r.Min.Y; y < r.Max.Y; y += rows {
		part := image.Rect(r.Min.X, y, r.Max.X, min(y+rows, r.Max.Y))
		e := &enc{}
		e.u32(token)
		e.u32(uint32(page))
		e.f64(dpi)
		e.u32(uint32(int32(part.Min.X)))
		e.u32(uint32(int32(part.Min.Y)))
		e.u32(uint32(int32(part.Max.X)))
		e.u32(uint32(int32(part.Max.Y)))
		ctx, cancel := context.WithTimeout(context.Background(), printPageTimeout)
		p, err := c.ctl.request(ctx, kindPrintPage, e.b)
		cancel()
		if err != nil {
			return fmt.Errorf("remote: rendering page %d for the printer: %w", page+1, err)
		}
		n := 4 * part.Dx()
		if len(p) != n*part.Dy() {
			return fmt.Errorf("remote: the app sent %d bytes for a print band of %v", len(p), part)
		}
		for row := 0; row < part.Dy(); row++ {
			o := dst.PixOffset(part.Min.X, part.Min.Y+row)
			copy(dst.Pix[o:o+n], p[row*n:(row+1)*n])
		}
	}
	return nil
}

// --- encoding ---

// printJob encodes a job without its Render (and its parent as a window
// ID).
func (e *enc) printJob(job platform.PrintJob, parent uint32) {
	e.u32(parent)
	e.str(job.Title)
	e.blob(job.PDF)
	e.u32(uint32(job.Pages))
	e.f64(job.PageSize.W)
	e.f64(job.PageSize.H)
	e.pageSetup(job.Setup)
}

func (d *dec) printJob() (platform.PrintJob, uint32) {
	parent := d.u32()
	job := platform.PrintJob{Title: d.str(), PDF: d.blob(), Pages: int(d.u32())}
	job.PageSize = platform.PrintSize{W: d.f64(), H: d.f64()}
	job.Setup = d.pageSetup()
	return job, parent
}

func (e *enc) pageSetup(s platform.PageSetup) {
	e.f64(s.Paper.W)
	e.f64(s.Paper.H)
	e.u8(uint8(s.Orientation))
}

func (d *dec) pageSetup() platform.PageSetup {
	s := platform.PageSetup{Paper: platform.PrintSize{W: d.f64(), H: d.f64()}, Orientation: platform.PageOrientation(d.u8())}
	if s.Orientation > platform.OrientationLandscape && d.err == nil {
		d.fail(fmt.Errorf("remote: page orientation %d", s.Orientation))
	}
	return s
}

func (e *enc) printResult(r platform.PrintResult) {
	e.boolean(r.Printed)
	e.pageSetup(r.Setup)
}

func (d *dec) printResult() platform.PrintResult {
	return platform.PrintResult{Printed: d.boolean(), Setup: d.pageSetup()}
}
