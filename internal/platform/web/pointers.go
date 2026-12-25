package web

import "github.com/kuronosu/tela/internal/platform"

// pointersOf turns the answers of the browser's media queries into the
// platform's: (pointer: coarse), (any-pointer: coarse) and (any-pointer: fine).
// Only the browser knows which pointer is the primary one: a phone's is the
// finger, also with a mouse beside it. Without any (pointer: none) it is a mouse.
func pointersOf(coarse, anyCoarse, anyFine bool) platform.PointerDevices {
	switch {
	case coarse && anyFine:
		return platform.PointersCoarseAndFine
	case coarse:
		return platform.PointersCoarse
	}
	return platform.PointerDevicesOf(true, anyCoarse)
}
