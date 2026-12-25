// Package codecs registers the three video decoders of Tela, VP8, VP9 and
// AV1, by importing their packages:
//
//	import _ "github.com/kuronosu/tela/video/codecs"
//
// An app that plays only one of the codecs imports its package (video/vp8,
// video/vp9 or video/av1) and links only that decoder: a file of another codec
// then fails with an error that names the import to add. The decoders are
// github.com/gen2brain/vpx (VP8 and VP9, from libvpx) and
// github.com/gen2brain/gav1d (AV1, from dav1d), pure Go ports with Go assembly
// for amd64, arm64 and riscv64; -tags noasm builds them without the assembly.
//
// A program for a browser does not have them, though the app imports them: the
// browser's own play, on https and on localhost. They are in one built with
// tela build -web -codecs, or with -tags telacodecs, for pages over plain http and
// browsers without WebCodecs, and add about 3.2 MB to it, 0.5 MB compressed with
// brotli and 0.8 MB with gzip.
//
// H.264, HEVC and AAC have none: they play with those of the system, where Tela uses
// them (see package video). What calls them adds about 170 KB to a program for Windows
// that plays video, and there H.264 of 1080p goes at some 270 frames per second in a
// virtual machine of 6 cores. On Linux it is about 290 KB, and some 350 frames per
// second.
//
// What they add to a stripped linux/amd64 binary, about:
//
//	                 asm      noasm
//	video/vp8      +94 KB     +37 KB
//	video/vp9     +135 KB     +61 KB
//	video/av1     +647 KB    +369 KB
//	video/codecs  +856 KB    +442 KB
//
// How fast they decode 1080p at about 5 Mbit/s, in frames per second, on a
// 6-core desktop CPU (Intel Core i5-10400):
//
//	             asm                 noasm
//	      1 thread  12 threads   1 thread  12 threads
//	VP8        132         524         41         176
//	VP9         73         175         29          80
//	AV1         52         192          8          29
package codecs

import (
	_ "github.com/kuronosu/tela/video/av1"
	_ "github.com/kuronosu/tela/video/vp8"
	_ "github.com/kuronosu/tela/video/vp9"
)
