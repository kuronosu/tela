// Package vp8 registers the VP8 decoder of Tela's video:
//
//	import _ "github.com/kuronosu/tela/video/vp8"
//
// after which the player plays VP8 tracks. The package has no API of its own.
//
// The decoder is github.com/gen2brain/vpx (BSD-3-Clause), a port of libvpx in
// pure Go with Go assembly for amd64, arm64 and riscv64; building with
// -tags noasm gives pure Go. It decodes what VP8 has: 4:2:0 in 8 bits,
// studio range, BT.601. See package codecs for the size and the speed.
//
// In a program for a browser, whose own decoder plays it, the import adds
// nothing unless it is built with tela build -web -codecs (the build tag
// telacodecs); see package codecs.
package vp8
