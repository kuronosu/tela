package main

import (
	"crypto/rand"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kuronosu/tela/web"
)

// What is on a board. Lengths and places are in units of the board, which are
// pixels when it is seen at 100 %.

// Kind says what an item is.
type Kind string

// The kinds of items.
const (
	KindNote    Kind = "note"
	KindPen     Kind = "pen"
	KindRect    Kind = "rect"
	KindEllipse Kind = "ellipse"
	KindArrow   Kind = "arrow"
	KindText    Kind = "text"
)

// Tone is a place in the palette and never a color, so that a board looks right
// in the light and in the dark, and in whatever look the app has. People have
// one too.
type Tone int

// The tones. Plain is the ink of lines and text, and the paper of notes.
const (
	Plain Tone = iota
	Faint
	Red
	Blue
	Green
	Ochre
	Plum
	Teal
	tones // how many there are
)

// Points are x, y, x, y..., from the item's position and in tenths of a unit:
// whole numbers are short to send, and a move of the item changes none.
type Points []int32

// At returns a point in units, from the item's position.
func (p Points) At(i int) (x, y float64) { return float64(p[2*i]) / 10, float64(p[2*i+1]) / 10 }

// Len returns how many points there are.
func (p Points) Len() int { return len(p) / 2 }

// Item is a thing on a board. Items are shared between what is drawn, what is
// undone and what is sent, so nobody writes to one that is on a board: a change
// makes a new Item. Its address is therefore good to remember a drawing by.
type Item struct {
	ID   string `json:"id"`
	Kind Kind   `json:"k,omitempty"`
	// X and Y are the top left corner, W and H the size.
	X float64 `json:"x,omitzero"`
	Y float64 `json:"y,omitzero"`
	W float64 `json:"w,omitzero"`
	H float64 `json:"h,omitzero"`
	// Points of a pen are its line. Those of an arrow are three: where it
	// starts, the control point of its curve, and its head.
	Points Points `json:"p,omitempty"`
	// Text of a note, a shape or a text.
	Text string `json:"t,omitempty"`
	// Font is the size of the letters, 0 for the kind's own, and Line the
	// width of the line.
	Font float64 `json:"f,omitzero"`
	Line float64 `json:"l,omitzero"`
	Fill bool    `json:"fill,omitzero"` // of a shape
	Tone Tone    `json:"c,omitzero"`
	// Z is the order, the lowest behind. There is always a number between two
	// others, so putting an item somewhere changes that item alone.
	Z float64 `json:"z,omitzero"`
	// By is the name of who made it. Nobody proves a name here.
	By string `json:"by,omitempty"`
}

// Props are properties of an item, those that a change sets.
type Props int

// The properties that can change. What makes sense only together is one.
const (
	SetPlace  Props = 1 << iota // X and Y
	SetSize                     // W and H
	SetPoints                   // Points
	SetText                     // Text
	SetFont                     // Font
	SetLine                     // Line
	SetFill                     // Fill
	SetTone                     // Tone
	SetZ                        // Z
)

// set gives it the properties that from has.
func (it *Item) set(from Item, p Props) {
	if p&SetPlace != 0 {
		it.X, it.Y = from.X, from.Y
	}
	if p&SetSize != 0 {
		it.W, it.H = from.W, from.H
	}
	if p&SetPoints != 0 {
		it.Points = from.Points
	}
	if p&SetText != 0 {
		it.Text = from.Text
	}
	if p&SetFont != 0 {
		it.Font = from.Font
	}
	if p&SetLine != 0 {
		it.Line = from.Line
	}
	if p&SetFill != 0 {
		it.Fill = from.Fill
	}
	if p&SetTone != 0 {
		it.Tone = from.Tone
	}
	if p&SetZ != 0 {
		it.Z = from.Z
	}
}

// differs returns those of the properties p that two items do not share.
func (it Item) differs(b Item, p Props) Props {
	var d Props
	for prop, differ := range map[Props]bool{
		SetPlace:  it.X != b.X || it.Y != b.Y,
		SetSize:   it.W != b.W || it.H != b.H,
		SetPoints: !slices.Equal(it.Points, b.Points),
		SetText:   it.Text != b.Text,
		SetFont:   it.Font != b.Font,
		SetLine:   it.Line != b.Line,
		SetFill:   it.Fill != b.Fill,
		SetTone:   it.Tone != b.Tone,
		SetZ:      it.Z != b.Z,
	} {
		if differ {
			d |= prop
		}
	}
	return d & p
}

// Box is a rectangle of the board.
type Box struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// Box returns the item's.
func (it Item) Box() Box { return Box{it.X, it.Y, it.W, it.H} }

// Fit returns the item as it is when what was in the box from, itself or a
// whole selection, fills the box to, and the properties that this changes: the
// place alone for a move.
func (it Item) Fit(from, to Box) (Item, Props) {
	scale := func(from, to float64) float64 {
		if from == 0 {
			return 1 // a straight line has no width to stretch
		}
		return to / from
	}
	sx, sy := scale(from.W, to.W), scale(from.H, to.H)
	it.X, it.Y = round(to.X+(it.X-from.X)*sx), round(to.Y+(it.Y-from.Y)*sy)
	if sx == 1 && sy == 1 {
		return it, SetPlace
	}
	it.W, it.H = round(it.W*sx), round(it.H*sy)
	p := SetPlace | SetSize
	if len(it.Points) > 0 {
		points := slices.Clone(it.Points)
		for i := range points {
			points[i] = int32(math.Round(float64(points[i]) * [2]float64{sx, sy}[i%2]))
		}
		it.Points, p = points, p|SetPoints
	}
	if it.Kind == KindText {
		it.Font, p = round(it.Font*sy), p|SetFont
	}
	return it, p
}

// tidy puts the position of an item with points, which while it is drawn is
// where it began, at the top left corner of its points, and gives it its size.
func (it Item) tidy() Item {
	if len(it.Points) < 2 {
		return it
	}
	left, top, right, bottom := it.Points[0], it.Points[1], it.Points[0], it.Points[1]
	for i := 0; i < len(it.Points); i += 2 {
		left, right = min(left, it.Points[i]), max(right, it.Points[i])
		top, bottom = min(top, it.Points[i+1]), max(bottom, it.Points[i+1])
	}
	points := slices.Clone(it.Points)
	for i := 0; i < len(points); i += 2 {
		points[i] -= left
		points[i+1] -= top
	}
	it.Points = points
	it.X, it.Y = round(it.X+float64(left)/10), round(it.Y+float64(top)/10)
	it.W, it.H = float64(right-left)/10, float64(bottom-top)/10
	return it
}

// round takes a length to tenths, which are fine enough and short to send.
func round(v float64) float64 { return math.Round(v*10) / 10 }

// newID makes the ID of an item: 80 random bits, so that nobody has to ask the
// server for one.
func newID() string { return rand.Text()[:16] }

// The limits of an item, which the server refuses to go over.
const (
	maxPoints = 2000   // of a stroke
	maxText   = 2000   // characters
	maxName   = 40     // characters of a person's name, and of a board's
	maxPlace  = 1e6    // units from the origin
	maxSide   = 20_000 // units of width and height
	maxFont   = 1000   // units
	maxLine   = 100    // units
	maxZ      = 1e9
)

// check says what is wrong with an item, nil when nothing is. The server asks
// it of what clients send, and the client of what it is about to send.
func (it Item) check() error {
	points := 0
	switch it.Kind {
	case KindNote, KindRect, KindEllipse, KindText:
	case KindArrow:
		points = 3
	case KindPen:
		points = min(max(it.Points.Len(), 1), maxPoints)
	default:
		return invalid("There is no such kind of item.")
	}
	for _, p := range it.Points {
		if p < -maxSide*10 || p > maxSide*10 {
			return invalid("A point is too far from its item.")
		}
	}
	switch {
	case !validID(it.ID):
		return invalid("An item needs an ID.")
	case len(it.Points) != 2*points:
		return invalid("It has more points than it may, or less.")
	case !within(it.X, -maxPlace, maxPlace), !within(it.Y, -maxPlace, maxPlace), !within(it.Z, -maxZ, maxZ):
		return invalid("That is too far away.")
	case !within(it.W, 0, maxSide), !within(it.H, 0, maxSide):
		return invalid("That is too large.")
	case !within(it.Font, 0, maxFont), !within(it.Line, 0, maxLine), it.Tone < 0, it.Tone >= tones:
		return invalid("There is no such size or color.")
	case !validText(it.Text, maxText), !validText(it.By, maxName):
		return invalid("The text is too long, or has characters that are not text.")
	}
	return nil
}

// within is false for what is not a number, too.
func within(v, low, high float64) bool { return v >= low && v <= high }

func validText(s string, most int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= most &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' })
}

func validID(s string) bool {
	return s != "" && len(s) <= 32 && !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-'
	})
}

// checkName trims the name of a person or a board, and says what is wrong
// with it.
func checkName(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", invalid("Write a name.")
	case !validText(s, maxName) || strings.ContainsAny(s, "\n\t"):
		return "", invalid("Use 40 characters or less for the name.")
	}
	return s, nil
}

func invalid(message string) error { return web.Errorf(web.Invalid, "%s", message) }
