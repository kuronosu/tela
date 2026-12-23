package platform

import "syscall/js"

// CanvasPresenter is a Window of a page whose frames may reach it without
// its Present: a renderer draws them on a canvas of the window through a
// context of its own (WebGPU, ADR-354), and tells the window. It is found by
// a type assertion.
type CanvasPresenter interface {
	// TakeCanvas puts a canvas without a context in the place of the
	// window's, which had another kind, and gives it to use: a canvas has one
	// kind of context for its life. When use fails the window keeps the one it
	// had. The next frame must be whole. gone, unless nil, runs once the
	// canvas is no longer the window's: the window closed, or a Present,
	// which works as ever, took another.
	TakeCanvas(use func(canvas js.Value) (gone func(), err error)) error

	// CanvasPresented tells the window that a frame of its size was drawn on
	// the canvas; the first one shows the window, as a Present does.
	CanvasPresented()

	// CanvasLacks reports that the window asks for a present although nothing
	// changed.
	CanvasLacks() bool
}
