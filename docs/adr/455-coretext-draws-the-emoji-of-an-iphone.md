# ADR-455: CoreText draws the emoji of an iPhone

- **Date:** 2026-12-27
- **Status:** Proposed. Extends ADR-393.

## Decision

- On iOS, a color image of a system font that is not PNG is drawn by CoreText, once for each strike, and then goes the way of any other: the strike for the size, the mip levels, the cache.
- CoreText opens the same file and font that Tela shapes with, so the glyph numbers are the same, and also says where the image goes.
- Only the fonts of the system, and only on iOS. A font of the app is drawn the same everywhere; other programs carry a nil variable (`internal/text/sysglyphs.go`).

## Why

The images of the emoji font of an iPhone (all of them, in its four strikes, on iOS 27.2.1) are Apple's `emjc`, which is not documented: compressed with LZFSE, with filters and a color transform of its own. Reading it takes a decoder of some hundred lines, from the work of others who took it apart, that a version of iOS may break. The system always reads its own font.

If the font of a Mac has them too, the same code serves there.

## Changes

`internal/darwin/coretext_ios.go`, `internal/text` (`sysglyphs.go`, `sysglyphs_ios.go`, `bitmap.go`).
