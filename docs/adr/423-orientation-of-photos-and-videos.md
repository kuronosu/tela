# ADR-423: Photos and videos are shown upright

- **Date:** 2026-12-25
- **Status:** Accepted: the owner asked for the correction. Amends ADR-098, ADR-341 and ADR-374.

## Decision

- **Images** that Tela decodes (`Img`, `url()`, the images of an SVG) are turned by the Exif `Orientation` of a JPEG, or of a PNG that has it before its pixels, as CSS's `image-orientation: from-image` and Chromium do. A WebP is not, as in Chromium. Their natural size is that of the turned image. The pixels are turned once, 64 rows at a time as they are converted: a photo of 12 megapixels takes 1 MB more at the peak, and 34 ms.
- In a browser Tela's parser decides too: the file goes without its Exif data and the canvas turns the pixels.
- **Videos** are turned by the matrices of an MP4 (track, then movie) and by the roll of Matroska's projection, in quarters and mirrored. `VideoWidth` and `VideoHeight` are those of the turned picture. No decoder turns anything (`ffmpeg -noautorotate`): the player turns the planes, on the goroutine that decodes.
- What an app decodes itself (`h.Src`, `tela.BgImage`) stays as it is. There is no `image-orientation: none`, nor any new API.

## Why

What a phone takes upright was shown on its side. Turning the planes takes 1.5 ms for a frame of 1080p and 7.5 for 4K (4 and 15 in WebAssembly). Turning the drawing is free on a GPU, but costs the CPU rasterizer 3 to 12 ms and 17 to 80 on the UI's goroutine.

## What it changes

The leaf package `internal/orient` (the parser, the turns), `gfx.NewTurnedImage`, `media.Track.Turn`, `internal/video/planes`, `video`.
