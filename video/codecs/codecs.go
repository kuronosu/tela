// Package codecs registers the three video decoders of Tela (ADR-341), VP8,
// VP9 and AV1, by importing their packages:
//
//	import _ "github.com/kuronosu/tela/video/codecs"
//
// An app that plays only one of the codecs imports its package (video/vp8,
// video/vp9 or video/av1) and links only that decoder: a file of another codec
// then fails with an error that names the import to add. The decoders are
// github.com/gen2brain/vpx (VP8 and VP9, from libvpx) and
// github.com/gen2brain/gav1d (AV1, from dav1d), pure Go ports with Go assembly
// for amd64, arm64 and riscv64, pinned at v0.4.1; -tags noasm builds them
// without the assembly.
//
// What the three add to a binary, measured on examples/hello (linux/amd64,
// built with -trimpath -ldflags="-s -w", 16.1 MB without them):
//
//	                 asm       noasm
//	video/vp8       +94 KB     +37 KB
//	video/vp9      +135 KB     +61 KB
//	video/av1      +647 KB    +369 KB
//	video/codecs   +856 KB    +442 KB
//
// How fast they decode 1080p (150 frames of about 5 Mbit/s on an Intel Core
// i5-10400 with 6 cores and 12 threads, in frames per second; the player's
// threads are half of GOMAXPROCS, see each package):
//
//	                    asm                 noasm
//	             1 thread  12 threads   1 thread  12 threads
//	VP8              132        524         41        176
//	VP9               73        175         29         80
//	AV1               52        192          8         29
//
// and what the test vectors of libvpx (VP8 18 of 18, VP9 24 of 24) and libaom
// (AV1 23 of 23) say: every frame of every one of them has the md5 of the
// reference decoder, with the adapters of these packages and the library's
// default code paths, with and without noasm, and with 1, 8 and 16 threads.
package codecs

import (
	_ "github.com/kuronosu/tela/video/av1"
	_ "github.com/kuronosu/tela/video/vp8"
	_ "github.com/kuronosu/tela/video/vp9"
)
