// Package codecs registers the three video decoders of Tela, VP8, VP9 and
// AV1, by importing their packages:
//
//	import _ "github.com/kuronosu/tela/video/codecs"
//
// They are a fallback: package video plays with the platform's decoders first,
// and a program has these only if it asks, with this import or, on every system
// and with no change in the code, with tela build -codecs (also tela run, dev and
// package), which sets the build tag telacodecs. An app that plays only one of
// the codecs may import its package (video/vp8, video/vp9 or video/av1) and link
// only that decoder. The decoders are github.com/gen2brain/vpx (VP8 and VP9, from
// libvpx) and github.com/gen2brain/gav1d (AV1, from dav1d), pure Go ports with Go
// assembly for amd64, arm64 and riscv64; -tags noasm builds them without the
// assembly.
//
// A program for a browser does not have them, though the app imports them: the
// browser's own play, on https and on localhost. They are in one built with
// tela build -web -codecs, for pages over plain http and browsers without
// WebCodecs, and add about 3.2 MB to it, 0.5 MB compressed with brotli and
// 0.8 MB with gzip.
//
// H.264, HEVC and AAC have none: they play with those of the system, where Tela uses
// them (see package video). What calls them adds about 170 KB to a program for Windows
// that plays video, and there H.264 of 1080p goes at some 270 frames per second in a
// virtual machine of 6 cores. On Linux it is about 290 KB, and some 350 frames per
// second.
//
// What they add to examples/player, stripped, for linux/amd64, about:
//
//	                  asm      noasm
//	video/vp8      +0.23 MB   +0.17 MB
//	video/vp9      +0.43 MB   +0.35 MB
//	video/av1      +1.61 MB   +1.33 MB
//	video/codecs   +2.26 MB   +1.84 MB
//
// Compressed with gzip, video/codecs adds 0.89 MB of it. For windows/amd64 it
// adds 2.30 MB (0.90 with gzip), and for darwin/arm64 1.94 MB (0.77).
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
