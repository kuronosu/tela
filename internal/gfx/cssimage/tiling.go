package cssimage

import "math"

// Repeat is the CSS background-repeat property.
type Repeat uint8

const (
	RepeatBoth Repeat = iota
	RepeatX
	RepeatY
	RepeatNone
	RepeatSpace
	RepeatRound
)

// Axis is the tiling of a layer along one axis: tiles of Size, the first at
// Start, every Period, over [From, To) tiles.
type Axis struct {
	Size, Start, Period float32
	From, To            int
}

// Tiling returns the tiling along one axis of tiles of size t in the
// positioning area [a0, a0+a) at position pos, repeated per mode over the
// painting area [c0, c1).
func Tiling(mode Repeat, t, a0, a float32, pos LP, c0, c1 float32) Axis {
	ax := Axis{Size: t, Start: a0 + pos.Resolve(a-t), Period: t, From: 0, To: 1}
	switch mode {
	case RepeatNone:
		return ax
	case RepeatSpace:
		n := int(math.Floor(float64(a / t)))
		if n < 2 {
			return ax // one tile, placed by the position
		}
		// Whole tiles from edge to edge, the space shared between them.
		ax.Start = a0
		ax.Period = t + (a-float32(float32(n)*t))/float32(n-1)
	}
	const far = 1 << 30 // so that the tiles of both axes fit an int
	ax.From = int(min(max(math.Floor(float64((c0-ax.Start)/ax.Period)), -far), far))
	ax.To = int(min(max(math.Ceil(float64((c1-ax.Start)/ax.Period)), -far), far))
	return ax
}

// RoundTile returns the size of a tile of size t that RepeatRound rescales to
// fit a whole number of times in an area of size a.
func RoundTile(t, a float32) float32 {
	return a / float32(max(1, math.Round(float64(a/t))))
}
