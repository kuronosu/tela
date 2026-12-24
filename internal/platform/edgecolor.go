package platform

import "image/color"

// EdgeColorer is an optional interface of a [Window] that does not fill the
// screen of a phone: the system's bars are beside it (ADR-382).
type EdgeColorer interface {
	// SetEdgeColor tells the window the opaque color of its content's
	// background, which it paints under the bars. The bars' own texts are
	// then dark or light after [LightColor]. It is called on the UI thread
	// after the present of the first frame that has the color.
	SetEdgeColor(c color.NRGBA)
}

// LightColor reports whether dark text is the one to read on c.
func LightColor(c color.NRGBA) bool {
	return 299*int(c.R)+587*int(c.G)+114*int(c.B) >= 128*1000
}
