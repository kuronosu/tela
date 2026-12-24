package platform

// LayerPresenter is a Window of iOS whose frames may reach it without its
// Present: a renderer draws them on a CAMetalLayer of the window (ADR-384) and
// tells the window. It is found by a type assertion. See "Presenting on a
// layer" in the package documentation.
type LayerPresenter interface {
	// TakeLayer puts a new CAMetalLayer over what Present drew, with the
	// window's place, scale and color space (sRGB), and gives it to use, which
	// gives it a device. When use fails the window has no layer. The next
	// frame must be whole. An earlier layer goes.
	TakeLayer(use func(layer uintptr) (LayerUser, error)) error

	// LayerPresented tells the window that a frame of its size was presented
	// on the layer, inside the call that delivered the frame.
	LayerPresented()

	// LayerLacks reports that the window asks for a present although nothing
	// changed.
	LayerLacks() bool
}

// LayerUser is what the renderer that draws on a window's layer is told. Both
// run on the UI thread.
type LayerUser struct {
	// Suspend runs before the app is in the background, where iOS lets no
	// program use the GPU, with true: what it has must be done when Suspend
	// returns, and nothing more be given to it. With false, the app comes
	// back.
	Suspend func(on bool)
	// Gone runs once the layer is no longer the window's: the window closed,
	// or a Present, which works as ever, took it away.
	Gone func()
}
