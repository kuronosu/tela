// Package vp8 registers Tela's VP8 decoder, the fallback of package video
// where the platform has none:
//
//	import _ "github.com/kuronosu/tela/video/vp8"
//
// after which the player plays VP8 tracks on any desktop; tela build -codecs
// does the same without the import. The package has no API of its own.
//
// The decoder is github.com/gen2brain/vpx (BSD-3-Clause), a port of libvpx in
// pure Go with Go assembly for amd64, arm64 and riscv64; building with
// -tags noasm gives pure Go. It decodes what VP8 has: 4:2:0 in 8 bits,
// studio range, BT.601. See package codecs for the size and the speed.
//
// The platform's decoder plays first, where it has one. In a program for a
// browser the import adds nothing unless it is built with tela build -web
// -codecs (the build tag telacodecs); see package codecs.
package vp8
