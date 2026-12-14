# ADR-327: Native print dialogs (platform contract v19)

- **Date:** 2026-12-13
- **Status:** Accepted (the owner's choice). Amends §15.

## Decision

`Desktop.Print(job, done)` shows the OS print dialog and prints a job: its PDF, page count, page size in points, a `Render` of a band of page i at a DPI (`platform` does not import `gfx`) and an initial page setup. It answers once on the UI thread: printed, with the setup chosen; a zero result on cancel; `ErrUnsupported` where there is no dialog.

- **Linux:** the Print portal (`PreparePrint`, then `Print` with the PDF in a memfd).
- **Win32:** `PrintDlgExW`, then bands rendered at the printer's DPI (at most 600) sent through GDI, with copies, collation, ranges, paper and orientation.
- **Cocoa:** `NSPrintOperation` of a view drawing the PDF with CoreGraphics.
- **Headless** records jobs for tests; **remote** protocol 21: the host shows the dialog and asks the child for the bands.

## Why

Users know their OS's dialog, printers and drivers. The PDF goes where the OS prints PDFs; Win32 has no such path, so it gets pixels.

## Changes

`internal/platform` (print.go, desktop.go, doc.go), the backends, remote protocol 21. The public wrapper comes later.
