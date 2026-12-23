package style

import "testing"

func TestTouchAction(t *testing.T) {
	for class, want := range map[string]string{
		"":                                    "auto",
		"touch-auto":                          "auto",
		"touch-none":                          "none",
		"touch-manipulation":                  "manipulation",
		"touch-pan-x":                         "pan-x",
		"touch-pan-y touch-pinch-zoom":        "pan-y pinch-zoom",
		"touch-pan-left touch-pan-up":         "pan-left pan-up",
		"touch-pan-right touch-pan-down":      "pan-right pan-down",
		"touch-pan-x touch-pan-left":          "pan-left",
		"touch-none touch-pan-y":              "pan-y",
		"touch-manipulation touch-pinch-zoom": "pinch-zoom",
		"touch-pan-x touch-pan-y touch-none":  "none",
		"touch-pan-x touch-auto":              "auto",
	} {
		s := style(t, class)
		if got := s.TouchAction.String(); got != want {
			t.Errorf("%q is touch-action: %s, want %s", class, got, want)
		}
	}
	all := TouchPanX | TouchPanY | TouchPinchZoom
	for a, want := range map[TouchAction]TouchAction{TouchAuto: all, TouchManipulation: all, TouchNone: 0, TouchPanUp: TouchPanUp} {
		if got := a.Allowed(); got != want {
			t.Errorf("%v allows %v, want %v", a, got, want)
		}
	}
}
