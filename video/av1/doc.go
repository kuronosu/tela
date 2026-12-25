// Package av1 registers Tela's AV1 decoder, the fallback of package video
// where the platform has none:
//
//	import _ "github.com/kuronosu/tela/video/av1"
//
// after which the player plays AV1 tracks on any desktop; tela build -codecs
// does the same without the import. The package has no API of its own.
//
// The decoder is github.com/gen2brain/gav1d (BSD-2-Clause), a port of dav1d
// in pure Go with Go assembly for amd64, arm64 and riscv64. Building with
// -tags noasm gives pure Go, several times slower: 1080p then plays in real
// time only on several cores.
//
// It decodes 4:2:0, 4:2:2, 4:4:4 and monochrome, in 8, 10 and 12 bits, in
// the studio or the full range, with BT.601, BT.709 or BT.2020 matrix
// coefficients, and applies film grain. A stream with the identity matrix
// (RGB) decodes, but shows wrong colors. Of a stream of spatial layers it
// shows the highest. See package codecs for the size and the speed.
//
// The platform's decoder plays first, where it has one. In a program for a
// browser the import adds nothing unless it is built with tela build -web
// -codecs (the build tag telacodecs); see package codecs.
package av1
