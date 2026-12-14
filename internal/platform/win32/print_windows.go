//go:build windows

package win32

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/platform"
)

// Printing (platform contract v19, ADR-327): PrintDlgExW chooses the
// printer and its settings, then a goroutine spools the pages through GDI
// (see "Printing" in the platform package documentation; print.go has the
// pure half).
//
//   - The dialog is a modal dialog like the file dialogs (queueModal,
//     started outside a delivery pass). PrintDlgEx refuses a NULL owner,
//     so a job without a parent is owned by the hidden tray window.
//   - Its DEVMODE starts from the default printer's (PD_RETURNDEFAULT),
//     with the job's paper and orientation written in. PD_USEDEVMODECOPIESANDCOLLATE
//     is not set, so copies and collation come back in PRINTDLGEX and the
//     backend prints the copies itself, whatever the driver can do.
//     PD_HIDEPRINTTOFILE: a "print to file" port would need a file name
//     prompt; the PDF printers cover it.
//   - The DEVMODE and DEVNAMES are copied out and freed on the UI thread;
//     the spooling goroutine, locked to its OS thread, creates its own DC
//     with them (CreateDCW; GDI ignores the driver name of a printer), so
//     no GDI object crosses threads. It calls the job's Render there, off
//     the UI thread, as the contract says. Its outcome is posted back to
//     the message-only window (wmTelaPrint), and done runs from the pass
//     that follows. A job still spooling when Run returns is aborted
//     (AbortDoc) and its done dropped.

// PrintDlgEx flags (commdlg.h).
const (
	pdPageNums          = 0x00000002
	pdNoSelection       = 0x00000004
	pdCollate           = 0x00000010
	pdReturnDefault     = 0x00000400
	pdHidePrintToFile   = 0x00100000
	pdNoCurrentPage     = 0x00800000
	startPageGeneral    = 0xffffffff
	pdResultPrint       = 1
	maxPrintPageRanges  = 64
	wmTelaPrint         = 0x8000 + 0x43 // to the message-only window: a spooled job's outcome
	devmodeFieldsOffset = 72
	dmOrientation       = 0x1
	dmPaperSize         = 0x2
	dmPaperLength       = 0x4
	dmPaperWidth        = 0x8
	dmorientLandscape   = 2
	dmpaperUser         = 256
)

// GetDeviceCaps indices (wingdi.h).
const (
	capHorzRes         = 8
	capVertRes         = 10
	capLogPixelsX      = 88
	capLogPixelsY      = 90
	capPhysicalWidth   = 110
	capPhysicalHeight  = 111
	capPhysicalOffsetX = 112
	capPhysicalOffsetY = 113
)

var (
	comdlg32 = windows.NewLazySystemDLL("comdlg32.dll") // print dialog (ADR-178, ADR-327)

	procPrintDlgExW = comdlg32.NewProc("PrintDlgExW")

	procCreateDCW         = gdi32.NewProc("CreateDCW")
	procStartDocW         = gdi32.NewProc("StartDocW")
	procEndDoc            = gdi32.NewProc("EndDoc")
	procAbortDoc          = gdi32.NewProc("AbortDoc")
	procStartPage         = gdi32.NewProc("StartPage")
	procEndPage           = gdi32.NewProc("EndPage")
	procStretchDIBits     = gdi32.NewProc("StretchDIBits")
	procSetStretchBltMode = gdi32.NewProc("SetStretchBltMode")
	procSetBrushOrgEx     = gdi32.NewProc("SetBrushOrgEx")
)

// printDlgEx is PRINTDLGEXW. Its fields are 4 bytes or pointers, so Go's
// layout is C's on 32 and 64 bits (commdlg.h packs it by bytes on 32-bit
// Windows, where nothing needs padding).
type printDlgEx struct {
	structSize     uint32
	hwndOwner      uintptr
	devMode        uintptr
	devNames       uintptr
	dc             uintptr
	flags          uint32
	flags2         uint32
	exclusionFlags uint32
	nPageRanges    uint32
	nMaxPageRanges uint32
	pageRanges     *printPageRange
	minPage        uint32
	maxPage        uint32
	copies         uint32
	instance       uintptr
	printTemplate  *uint16
	callback       uintptr
	nPropertyPages uint32
	propertyPages  uintptr
	startPage      uint32
	resultAction   uint32
}

// printPageRange is PRINTPAGERANGE: 1-based pages.
type printPageRange struct{ from, to uint32 }

// docInfo is DOCINFOW.
type docInfo struct {
	size     int32
	docName  *uint16
	output   *uint16
	datatype *uint16
	fwType   uint32
}

// printInbox carries the outcomes of spooled jobs to the UI thread.
type printInbox struct {
	hwnd   uintptr // the message-only window
	mu     sync.Mutex
	done   []func()
	posted bool // a wmTelaPrint is in the queue
	closed bool // Run returned: jobs abort, outcomes are dropped
}

func (q *printInbox) push(fn func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.done = append(q.done, fn)
	if !q.posted {
		q.posted = postMessage(q.hwnd, wmTelaPrint, 0, 0)
	}
}

func (q *printInbox) take() []func() {
	q.mu.Lock()
	defer q.mu.Unlock()
	fns := q.done
	q.done, q.posted = nil, false
	return fns
}

func (q *printInbox) isClosed() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.closed
}

func (q *printInbox) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed, q.done = true, nil
}

// maxBandBytes bounds the RGBA pixels of one band of a page.
const maxBandBytes = 16 << 20

// errPrintQuit is the error of a job aborted because Run returned.
var errPrintQuit = errors.New("win32: printing was aborted: the app's event loop ended")

// Print shows PrintDlgExW and spools the job (see the comment at the top
// of the file).
func (d desktop) Print(job platform.PrintJob, done func(platform.PrintResult, error)) error {
	platform.CheckPrintJob(job, done != nil)
	b := d.b
	if b.closed {
		return errClosed
	}
	if err := procPrintDlgExW.Find(); err != nil {
		return fmt.Errorf("win32: no PrintDlgExW (%v): %w", err, platform.ErrUnsupported)
	}
	// COM is joined now (PrintDlgEx needs the apartment), so that a
	// thread that cannot have it fails the request at once.
	if err := b.desk.initCOM(); err != nil {
		return err
	}
	if b.desk.prints == nil {
		b.desk.prints = &printInbox{hwnd: b.msgHwnd}
	}
	b.queueModal(func() {
		s, err := b.showPrintDialog(job)
		switch {
		case err != nil:
			b.answer(func() { done(platform.PrintResult{}, err) })
		case s == nil:
			b.answer(func() { done(platform.PrintResult{}, nil) })
		default:
			inbox := b.desk.prints
			go func() {
				r, err := s.spool(job, inbox)
				inbox.push(func() { done(r, err) })
			}()
		}
	})
	return nil
}

// printMessages delivers the outcomes of spooled jobs (wmTelaPrint).
func (b *Backend) printMessages() {
	if b.desk.prints == nil {
		return
	}
	fns := b.desk.prints.take()
	for _, fn := range fns {
		b.answer(fn)
	}
	if len(fns) > 0 {
		b.notify()
	}
}

// printShutdown aborts the jobs still spooling and drops their outcomes.
func (b *Backend) printShutdown() {
	if b.desk.prints != nil {
		b.desk.prints.close()
	}
}

// spoolJob is what the dialog chose: the printer, its DEVMODE, the pages
// in print order.
type spoolJob struct {
	device  []uint16 // the printer's name, NUL-terminated
	devmode []byte
	order   []int
}

// showPrintDialog runs PrintDlgExW. It returns nil and a nil error when
// the user canceled (or only applied the settings).
func (b *Backend) showPrintDialog(job platform.PrintJob) (*spoolJob, error) {
	owner := ownerOf(job.Parent)
	if owner == 0 {
		hwnd, err := b.trayWindow()
		if err != nil {
			return nil, err
		}
		owner = hwnd
	}
	ranges := make([]printPageRange, maxPrintPageRanges)
	pd := printDlgEx{hwndOwner: owner}
	pd.structSize = uint32(unsafe.Sizeof(pd))
	pd.startPage = startPageGeneral

	// The default printer's settings, with the job's paper and
	// orientation. Without a default printer the dialog starts empty.
	pd.flags = pdReturnDefault
	if r, _, _ := procPrintDlgExW.Call(uintptr(unsafe.Pointer(&pd))); int32(uint32(r)) >= 0 && pd.devMode != 0 {
		presetDevmode(pd.devMode, job)
	}
	defer func() {
		globalFree(pd.devMode)
		globalFree(pd.devNames)
	}()

	pd.flags = pdNoSelection | pdNoCurrentPage | pdHidePrintToFile
	pd.nMaxPageRanges = maxPrintPageRanges
	pd.pageRanges = &ranges[0]
	pd.minPage, pd.maxPage = 1, uint32(job.Pages)
	pd.copies = 1
	r, _, _ := procPrintDlgExW.Call(uintptr(unsafe.Pointer(&pd)))
	runtime.KeepAlive(ranges)
	if hr := int32(uint32(r)); hr < 0 {
		return nil, hresultError("PrintDlgExW", hr)
	}
	if pd.resultAction != pdResultPrint {
		return nil, nil
	}
	s := &spoolJob{devmode: globalBytes(pd.devMode, devmodeSize), device: deviceName(pd.devNames)}
	if s.device == nil {
		return nil, errors.New("win32: the print dialog returned no printer")
	}
	var chosen []pageRange
	if pd.flags&pdPageNums != 0 {
		for _, rg := range ranges[:min(pd.nPageRanges, maxPrintPageRanges)] {
			chosen = append(chosen, pageRange{int(rg.from) - 1, int(rg.to) - 1})
		}
	}
	s.order = printOrder(job.Pages, chosen, int(pd.copies), pd.flags&pdCollate != 0)
	return s, nil
}

// presetDevmode writes the job's paper and orientation into the DEVMODE
// in the global memory h.
func presetDevmode(h uintptr, job platform.PrintJob) {
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return
	}
	defer procGlobalUnlock.Call(h)
	dm := unsafe.Slice((*byte)(ptrFromUintptr(p)), 84)
	if size := *(*uint16)(unsafe.Pointer(&dm[68])); size < 84 {
		return // a DEVMODE without the paper fields
	}
	fields := (*uint32)(unsafe.Pointer(&dm[devmodeFieldsOffset]))
	orientation := int16(1)
	if job.InitialOrientation() == platform.OrientationLandscape {
		orientation = dmorientLandscape
	}
	*(*int16)(unsafe.Pointer(&dm[76])) = orientation
	*fields |= dmOrientation
	if job.Setup.Paper.Empty() {
		return
	}
	code, w, l := devmodePaper(job.Setup.Paper)
	if code != 0 {
		*(*int16)(unsafe.Pointer(&dm[78])) = code
		*fields = *fields&^(dmPaperLength|dmPaperWidth) | dmPaperSize
		return
	}
	*(*int16)(unsafe.Pointer(&dm[78])) = dmpaperUser
	*(*int16)(unsafe.Pointer(&dm[80])) = l
	*(*int16)(unsafe.Pointer(&dm[82])) = w
	*fields |= dmPaperSize | dmPaperLength | dmPaperWidth
}

// devmodeSize returns the size of the DEVMODE at p: dmSize plus
// dmDriverExtra.
func devmodeSize(p unsafe.Pointer) int {
	h := unsafe.Slice((*byte)(p), 72)
	return int(*(*uint16)(unsafe.Pointer(&h[68]))) + int(*(*uint16)(unsafe.Pointer(&h[70])))
}

// globalBytes copies the global memory h, of the size size reports.
func globalBytes(h uintptr, size func(unsafe.Pointer) int) []byte {
	if h == 0 {
		return nil
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(h)
	n := size(ptrFromUintptr(p))
	if limit, _, _ := procGlobalSize.Call(h); n <= 0 || uintptr(n) > limit {
		return nil
	}
	return append([]byte(nil), unsafe.Slice((*byte)(ptrFromUintptr(p)), n)...)
}

// deviceName returns the printer's name from the DEVNAMES in h
// (wDeviceOffset, in characters from its start), NUL-terminated.
func deviceName(h uintptr) []uint16 {
	if h == 0 {
		return nil
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(h)
	size, _, _ := procGlobalSize.Call(h)
	all := unsafe.Slice((*uint16)(ptrFromUintptr(p)), size/2)
	if len(all) < 4 || int(all[1]) >= len(all) {
		return nil
	}
	name := all[all[1]:]
	for i, c := range name {
		if c == 0 {
			if i == 0 {
				return nil
			}
			return append([]uint16(nil), name[:i+1]...)
		}
	}
	return nil
}

func globalFree(h uintptr) {
	if h != 0 {
		procGlobalFree.Call(h)
	}
}

// spool prints the pages on a DC of its own, on the calling goroutine
// (off the UI thread), and returns the setup the DC has.
func (s *spoolJob) spool(job platform.PrintJob, inbox *printInbox) (platform.PrintResult, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var dm uintptr
	if len(s.devmode) > 0 {
		dm = uintptr(unsafe.Pointer(&s.devmode[0]))
	}
	dc, _, e := procCreateDCW.Call(0, uintptr(unsafe.Pointer(&s.device[0])), 0, dm)
	runtime.KeepAlive(s)
	if dc == 0 {
		return platform.PrintResult{}, winError("CreateDCW for the printer", e)
	}
	defer procDeleteDC.Call(dc)
	caps := readDeviceCaps(dc)
	landscape := len(s.devmode) >= 78 && *(*int16)(unsafe.Pointer(&s.devmode[76])) == dmorientLandscape &&
		*(*uint32)(unsafe.Pointer(&s.devmode[devmodeFieldsOffset]))&dmOrientation != 0
	setup := platform.PageSetup{Paper: paperOf(caps), Orientation: platform.OrientationPortrait}
	if landscape {
		setup.Orientation = platform.OrientationLandscape
	}
	const halftone = 4
	procSetStretchBltMode.Call(dc, halftone)
	procSetBrushOrgEx.Call(dc, 0, 0, 0) // after HALFTONE, as its documentation asks

	title := job.Title
	if title == "" {
		title = "Document"
	}
	di := docInfo{docName: utf16(title)}
	di.size = int32(unsafe.Sizeof(di))
	if r, _, e := procStartDocW.Call(dc, uintptr(unsafe.Pointer(&di))); int32(r) <= 0 {
		return platform.PrintResult{}, winError("StartDocW", e)
	}
	runtime.KeepAlive(di)
	if err := s.pages(dc, caps, job, inbox); err != nil {
		procAbortDoc.Call(dc)
		return platform.PrintResult{}, err
	}
	if r, _, e := procEndDoc.Call(dc); int32(r) <= 0 {
		return platform.PrintResult{}, winError("EndDoc", e)
	}
	return platform.PrintResult{Printed: true, Setup: setup}, nil
}

// pages prints the pages in order, each in bands.
func (s *spoolJob) pages(dc uintptr, caps deviceCaps, job platform.PrintJob, inbox *printInbox) error {
	place := placePage(job.PageSize, caps)
	bands := pageBands(place, maxBandBytes)
	for _, page := range s.order {
		if inbox.isClosed() {
			return errPrintQuit
		}
		if r, _, e := procStartPage.Call(dc); int32(r) <= 0 {
			return winError("StartPage", e)
		}
		for _, bd := range bands {
			if bd.dst.Dy() <= 0 || bd.dst.Dx() <= 0 {
				continue
			}
			img := platform.NewPrintBand(bd.src)
			if err := renderBand(job, page, place.dpi, img); err != nil {
				return err
			}
			if err := stretchBand(dc, img, bd.dst); err != nil {
				return err
			}
		}
		if r, _, e := procEndPage.Call(dc); int32(r) <= 0 {
			return winError("EndPage", e)
		}
	}
	return nil
}

// renderBand calls the job's Render, turning a panic into an error (it
// runs on the spooling goroutine, where a panic would end the process).
func renderBand(job platform.PrintJob, page int, dpi float64, img *image.RGBA) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("win32: rendering page %d for the printer panicked: %v", page+1, r)
		}
	}()
	if err := job.Render(page, dpi, img); err != nil {
		return fmt.Errorf("win32: rendering page %d for the printer: %w", page+1, err)
	}
	return nil
}

// stretchBand sends img to the device rectangle dst as a bottom-up
// 24-bit DIB.
func stretchBand(dc uintptr, img *image.RGBA, dst image.Rectangle) error {
	pix, _ := dib24(img)
	bmi := bitmapInfoHeader{
		width:    int32(img.Rect.Dx()),
		height:   int32(img.Rect.Dy()), // positive: bottom-up
		planes:   1,
		bitCount: 24,
	}
	bmi.size = uint32(unsafe.Sizeof(bmi))
	const (
		dibRGBColors = 0
		srcCopy      = 0x00CC0020
		gdiError     = 0xFFFFFFFF
	)
	r, _, e := procStretchDIBits.Call(dc,
		uintptr(int32(dst.Min.X)), uintptr(int32(dst.Min.Y)), uintptr(dst.Dx()), uintptr(dst.Dy()),
		0, 0, uintptr(img.Rect.Dx()), uintptr(img.Rect.Dy()),
		uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&bmi)), dibRGBColors, srcCopy)
	runtime.KeepAlive(pix)
	if r == 0 || uint32(r) == gdiError {
		return winError("StretchDIBits to the printer", e)
	}
	return nil
}

// readDeviceCaps reads a printer DC's resolution, paper and printable
// area.
func readDeviceCaps(dc uintptr) deviceCaps {
	get := func(i uintptr) int {
		r, _, _ := procGetDeviceCaps.Call(dc, i)
		return int(int32(r))
	}
	return deviceCaps{
		dpiX: get(capLogPixelsX), dpiY: get(capLogPixelsY),
		paperW: get(capPhysicalWidth), paperH: get(capPhysicalHeight),
		offX: get(capPhysicalOffsetX), offY: get(capPhysicalOffsetY),
		horzRes: get(capHorzRes), vertRes: get(capVertRes),
	}
}
