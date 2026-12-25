package core

import (
	"errors"

	"github.com/kuronosu/tela/internal/gfx"
)

// InspectJSON is an InspectNode as `tela inspect` and the tools socket of
// tela dev (ADR-299) write it: rectangles are {x, y, width, height}, which
// is easier to read than two corners, and what is empty is left out. It is
// a type apart because core does not import encoding/json (LogLevel).
type InspectJSON struct {
	Kind      string         `json:"kind"`
	Key       string         `json:"key,omitempty"`
	Component string         `json:"component,omitempty"`
	Element   ElementID      `json:"element,omitempty"`
	Src       string         `json:"src,omitempty"`
	Rect      jsonRect       `json:"rect"`
	Bounds    *jsonRect      `json:"bounds,omitempty"`
	Margin    Edges          `json:"margin,omitzero"`
	Border    Edges          `json:"border,omitzero"`
	Padding   Edges          `json:"padding,omitzero"`
	Text      string         `json:"text,omitempty"`
	Lines     int            `json:"lines,omitempty"`
	Inline    []string       `json:"inline,omitempty"`
	Fragments []jsonFragment `json:"fragments,omitempty"`
	InlineBox bool           `json:"inlineBox,omitempty"`
	Style     StyleSummary   `json:"style"`
	Children  []InspectJSON  `json:"children,omitempty"`
	More      int            `json:"more,omitempty"`
}

type jsonRect struct {
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

type jsonFragment struct {
	Inline int      `json:"inline"`
	Line   int      `json:"line"`
	Rect   jsonRect `json:"rect"`
}

func rectJSON(r gfx.Rect) jsonRect { return jsonRect{r.X0, r.Y0, r.Width(), r.Height()} }

func (r jsonRect) rect() gfx.Rect { return gfx.RectXYWH(r.X, r.Y, r.Width, r.Height) }

// MarshalJSON is an error: the fields of n are not those of its JSON.
func (n InspectNode) MarshalJSON() ([]byte, error) {
	return nil, errors.New("core: an InspectNode is written as its JSON()")
}

// JSON returns the node as it is written.
func (n InspectNode) JSON() InspectJSON {
	j := InspectJSON{
		Kind: n.Kind, Key: n.Key, Component: n.Component, Element: n.Element, Src: n.Src,
		Rect: rectJSON(n.Rect), Margin: n.Margin, Border: n.Border, Padding: n.Padding,
		Text: n.Text, Lines: n.Lines, Inline: n.Inline, InlineBox: n.InlineBox,
		Style: n.Style, More: n.More,
	}
	if n.Bounds != nil {
		r := rectJSON(*n.Bounds)
		j.Bounds = &r
	}
	for _, f := range n.Fragments {
		j.Fragments = append(j.Fragments, jsonFragment{f.Inline, f.Line, rectJSON(f.Rect)})
	}
	for _, c := range n.Children {
		j.Children = append(j.Children, c.JSON())
	}
	return j
}

// Node returns the node that JSON wrote.
func (j InspectJSON) Node() InspectNode {
	n := InspectNode{
		Kind: j.Kind, Key: j.Key, Component: j.Component, Element: j.Element, Src: j.Src,
		Rect: j.Rect.rect(), Margin: j.Margin, Border: j.Border, Padding: j.Padding,
		Text: j.Text, Lines: j.Lines, Inline: j.Inline, InlineBox: j.InlineBox,
		Style: j.Style, More: j.More,
	}
	if j.Bounds != nil {
		r := j.Bounds.rect()
		n.Bounds = &r
	}
	for _, f := range j.Fragments {
		n.Fragments = append(n.Fragments, InspectFragment{Inline: f.Inline, Line: f.Line, Rect: f.Rect.rect()})
	}
	for _, c := range j.Children {
		n.Children = append(n.Children, c.Node())
	}
	return n
}
