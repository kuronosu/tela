package svg

import "strings"

// Paint order (SVG 2, section 13.6, as svgtypes parses it).
const (
	orderFill uint8 = iota
	orderStroke
	orderMarkers
)

// parsePaintOrder parses paint-order. Like svgtypes it never fails: a
// value it cannot read is the default order (fill, stroke, markers).
func parsePaintOrder(s string) ([3]uint8, bool) {
	def := [3]uint8{orderFill, orderStroke, orderMarkers}
	order := def
	f := strings.Fields(s)
	if len(f) > 3 {
		return def, true
	}
	for count, name := range f {
		var k uint8
		switch name {
		case "normal":
			return def, true
		case "fill":
			k = orderFill
		case "stroke":
			k = orderStroke
		case "markers":
			k = orderMarkers
		default:
			return def, true
		}
		i := -1
		for j := count; j < 3; j++ {
			if order[j] == k {
				i = j
			}
		}
		if i < 0 {
			return def, true
		}
		// Move k to position count, keeping the others in order.
		copy(order[count+1:i+1], order[count:i])
		order[count] = k
	}
	return order, true
}
