// Package av1 registers the AV1 decoder of Tela's video:
//
//	import _ "github.com/kuronosu/tela/video/av1"
//
// after which the player plays AV1 tracks. The package has no API of its own.
//
// The decoder is github.com/gen2brain/gav1d (BSD-2-Clause), a port of dav1d
// in pure Go with Go assembly for amd64, arm64 and riscv64. Building with
// -tags noasm gives pure Go, several times slower: 1080p then plays in real
// time only on several cores.
//
// It decodes 4:2:0, 4:2:2, 4:4:4 and monochrome, in 8, 10 and 12 bits, in
// the studio or the full range, with BT.601, BT.709, BT.2020 or identity
// (RGB) matrix coefficients, and applies film grain. Of a stream of spatial
// layers it shows the highest. See package codecs for the size and the speed.
//
// In a program for a browser, whose own decoder plays it, the import adds
// nothing unless it is built with tela build -web -codecs (the build tag
// telacodecs); see package codecs.
package av1
