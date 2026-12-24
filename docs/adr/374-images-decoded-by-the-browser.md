# ADR-374: Images that the browser decodes

- **Date:** 2026-12-24
- **Status:** Proposed (the owner approved the work; reviews the behavior). Extends ADR-098 and ADR-350.

## Decision

- In a browser, a PNG, JPEG or WebP of 65,536 pixels or more (`Img`, `url()`) is decoded by `createImageBitmap`, off the page's thread. Its pixels come back through a canvas, some rows at a time.
- Its size is read from the header, so the layout is the final one from the start; the pixels are painted when they come. A window's first frame waits for them as for its fonts, 1 s at most.
- Go decodes what a browser would show otherwise (Exif in a PNG or WebP, moving images, CMYK), what it refuses, everything where a canvas does not tell its real pixels, and what a tree without a window draws. A JPEG goes without its Exif data: images are not turned, as on the other systems.
- No API changes, and nothing changes outside a browser.

## Why

Go has one thread there: a JPEG of 3 megapixels held the page 140 to 280 ms, and now 15 to 30 at most, on a busy computer. Go in web workers would take 27 MB each and have no use here: the browser has the threads.

## Changes

`internal/core/webimage*.go`. A JPEG's pixels differ from Go's by up to 4 of 255.
