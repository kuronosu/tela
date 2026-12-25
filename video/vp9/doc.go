// Package vp9 registers the VP9 decoder of Tela's video:
//
//	import _ "github.com/kuronosu/tela/video/vp9"
//
// after which the player plays VP9 tracks. The package has no API of its own.
//
// The decoder is github.com/gen2brain/vpx (BSD-3-Clause), a port of libvpx in
// pure Go with Go assembly for amd64, arm64 and riscv64; building with
// -tags noasm gives pure Go. It decodes all four profiles: 4:2:0, 4:2:2,
// 4:4:0 and 4:4:4, in 8, 10 and 12 bits, in the studio or the full range,
// with BT.601, BT.709, BT.2020 or sRGB colors. See package codecs for the
// size and the speed.
//
// In a program for a browser, whose own decoder plays it, the import adds
// nothing unless it is built with tela build -web -codecs (the build tag
// telacodecs); see package codecs.
package vp9
