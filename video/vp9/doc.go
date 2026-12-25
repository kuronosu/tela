// Package vp9 registers Tela's VP9 decoder, the fallback of package video
// where the platform has none:
//
//	import _ "github.com/kuronosu/tela/video/vp9"
//
// after which the player plays VP9 tracks on any desktop; tela build -codecs
// does the same without the import. The package has no API of its own.
//
// The decoder is github.com/gen2brain/vpx (BSD-3-Clause), a port of libvpx in
// pure Go with Go assembly for amd64, arm64 and riscv64; building with
// -tags noasm gives pure Go. It decodes all four profiles: 4:2:0, 4:2:2,
// 4:4:0 and 4:4:4, in 8, 10 and 12 bits, in the studio or the full range,
// with BT.601, BT.709 or BT.2020 colors. A stream in sRGB decodes, but shows
// wrong colors. See package codecs for the size and the speed.
//
// The platform's decoder plays first, where it has one. In a program for a
// browser the import adds nothing unless it is built with tela build -web
// -codecs (the build tag telacodecs); see package codecs.
package vp9
