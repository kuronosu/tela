package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/layout"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
)

// InspectNode describes one box of the laid-out tree, for `tela inspect
// --layout` (ARCHITECTURE section 17), tests and debugging. Values are
// plain data; the JSON tags give the serialized form.
type InspectNode struct {
	// Kind is the primitive ("root", "div", "h1", "button"...) or
	// "anonymous" for an anonymous paragraph box, "portal" for a portal layer.
	Kind string `json:"kind"`
	// Key is the element's key formatted with %v, if it has one.
	Key string `json:"key,omitempty"`
	// Component is the function name of the component that produced the
	// element, if any ("main.Counter").
	Component string `json:"component,omitempty"`
	// Element is the box's element in an instrumented tree (ElementID,
	// instrument.go), 0 otherwise.
	Element ElementID `json:"element,omitempty"`
	// Src is where the app's code made the element ("settings.go:42": the
	// path relative to the working directory, else the module's, see
	// SourceSite.Rel and Tree.AppSite) in an instrumented tree in dev
	// mode, "" otherwise.
	Src string `json:"src,omitempty"`
	// Rect is the border box in absolute logical pixels (unrounded), as
	// layout placed it: scroll offsets and transforms are not applied.
	Rect gfx.Rect `json:"rect"`
	// Bounds is the box as painted in window coordinates: the bounding
	// box of the border box moved by the scroll offsets of the
	// containers around it and by the transforms of the box and its
	// ancestors (ElementRef.Bounds). Nil when it is Rect.
	Bounds *gfx.Rect `json:"bounds,omitempty"`
	// Margin, Border and Padding are the resolved edges.
	Margin  Edges `json:"margin"`
	Border  Edges `json:"border"`
	Padding Edges `json:"padding"`
	// Text is the text of a paragraph box, with the number of lines it
	// is broken into.
	Text  string `json:"text,omitempty"`
	Lines int    `json:"lines,omitempty"`
	// Inline lists the inline elements of a paragraph box ("strong",
	// "span"...), in order.
	Inline []string `json:"inline,omitempty"`
	// Fragments are the fragments of those inline elements, by line: one
	// per line an element is on (and per bidi run that separates its
	// content), with the index of the element in Inline and its border
	// box in absolute logical pixels (padding and borders included).
	Fragments []InspectFragment `json:"fragments,omitempty"`
	// InlineBox reports an atomic inline (an inline-block, inline-flex or
	// inline image box, a Button in text): a child of a paragraph box,
	// placed on one of its lines.
	InlineBox bool `json:"inlineBox,omitempty"`
	// Style summarizes the computed style.
	Style    StyleSummary  `json:"style"`
	Children []InspectNode `json:"children,omitempty"`
	// More counts the children left out past the depth asked for
	// (Tree.InspectDepth), 0 when Children has them all: inspect the
	// node's Element with a depth to get them (an anonymous box has none:
	// inspect its parent deeper).
	More int `json:"more,omitempty"`
}

// jsonRect is the serialized form of a rectangle: the origin and the size
// in logical pixels, which is easier to read than two corners.
type jsonRect struct {
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}

// MarshalJSON writes the node with the same fields as the struct, in the
// same order, except that rect and bounds are {x, y, width, height}
// instead of the two corners of a gfx.Rect, margin, border and padding are
// left out when all four edges are zero, and text is not HTML-escaped ("&"
// stays "&").
func (n InspectNode) MarshalJSON() ([]byte, error) {
	var bounds *jsonRect
	if n.Bounds != nil {
		bounds = &jsonRect{n.Bounds.X0, n.Bounds.Y0, n.Bounds.Width(), n.Bounds.Height()}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	err := enc.Encode(struct {
		Kind      string        `json:"kind"`
		Key       string        `json:"key,omitempty"`
		Component string        `json:"component,omitempty"`
		Element   ElementID     `json:"element,omitempty"`
		Src       string        `json:"src,omitempty"`
		Rect      jsonRect      `json:"rect"`
		Bounds    *jsonRect     `json:"bounds,omitempty"`
		Margin    Edges         `json:"margin,omitzero"`
		Border    Edges         `json:"border,omitzero"`
		Padding   Edges         `json:"padding,omitzero"`
		Text      string        `json:"text,omitempty"`
		Lines     int           `json:"lines,omitempty"`
		Inline    []string      `json:"inline,omitempty"`
		Fragments []jsonFrag    `json:"fragments,omitempty"`
		InlineBox bool          `json:"inlineBox,omitempty"`
		Style     StyleSummary  `json:"style"`
		Children  []InspectNode `json:"children,omitempty"`
		More      int           `json:"more,omitempty"`
	}{
		n.Kind, n.Key, n.Component, n.Element, n.Src,
		jsonRect{n.Rect.X0, n.Rect.Y0, n.Rect.Width(), n.Rect.Height()}, bounds,
		n.Margin, n.Border, n.Padding, n.Text, n.Lines, n.Inline, jsonFrags(n.Fragments), n.InlineBox, n.Style, n.Children, n.More,
	})
	return bytes.TrimRight(buf.Bytes(), "\n"), err
}

// InspectFragment is a fragment of an inline element of a paragraph.
type InspectFragment struct {
	// Inline is the element's index in InspectNode.Inline.
	Inline int `json:"inline"`
	// Line is the line of the paragraph it is on.
	Line int `json:"line"`
	// Rect is its border box in absolute logical pixels.
	Rect gfx.Rect `json:"rect"`
}

// jsonFrag is the serialized form of a fragment: its rect as {x, y,
// width, height}.
type jsonFrag struct {
	Inline int      `json:"inline"`
	Line   int      `json:"line"`
	Rect   jsonRect `json:"rect"`
}

func jsonFrags(fs []InspectFragment) []jsonFrag {
	var out []jsonFrag
	for _, f := range fs {
		out = append(out, jsonFrag{f.Inline, f.Line, jsonRect{f.Rect.X0, f.Rect.Y0, f.Rect.Width(), f.Rect.Height()}})
	}
	return out
}

// Edges are four edge lengths in logical pixels.
type Edges struct {
	Top    float32 `json:"top"`
	Right  float32 `json:"right"`
	Bottom float32 `json:"bottom"`
	Left   float32 `json:"left"`
}

// StyleSummary is a compact, CSS-like view of a computed style: enough to
// tell why a box got its geometry and color.
type StyleSummary struct {
	// Classes are the element's class strings, joined by spaces.
	Classes  string `json:"classes,omitempty"`
	Display  string `json:"display"`
	Position string `json:"position,omitempty"`
	// Direction is "rtl" for a right-to-left element (Dir; inherited).
	Direction string `json:"direction,omitempty"`
	Width     string `json:"width,omitempty"`
	Height    string `json:"height,omitempty"`
	MinWidth  string `json:"minWidth,omitempty"`
	MaxWidth  string `json:"maxWidth,omitempty"`
	// Flex is "row wrap gap 16px/16px justify center items center" for
	// flex containers.
	Flex     string `json:"flex,omitempty"`
	FlexItem string `json:"flexItem,omitempty"` // "grow 1 shrink 1 basis auto"
	// Grid is "cols 240px 1fr rows auto gap 16px/16px" for grid
	// containers (with auto tracks, flow and alignment when set).
	Grid string `json:"grid,omitempty"`
	// GridItem is "col 1 / span 2 row auto / auto" for elements with a
	// grid placement.
	GridItem   string `json:"gridItem,omitempty"`
	Color      string `json:"color"`
	Background string `json:"background,omitempty"`
	// Font is "700 48px/1 Inter": weight, size, line height and the
	// family that drew the box's text, the family of the faces that
	// shaped the most of its visible glyphs (text.Layout.DominantFamily;
	// for a text field, those of its displayed text). A box with no
	// visible text gives the family its text would start with: the first
	// family of its font-family stack that has a font (the face of its
	// span box, text.Collection.StyleFace), the stack's first name only
	// when the tree has no font at all.
	Font      string  `json:"font"`
	TextAlign string  `json:"textAlign,omitempty"`
	Opacity   float32 `json:"opacity"`
	// Errors are the class errors of the element's classes.
	Errors []string `json:"errors,omitempty"`
}

// Inspect returns the box tree with its layout, after the last Frame.
func (t *Tree) Inspect() InspectNode {
	if t.rootBox == nil || t.rootBox.cs == nil {
		return InspectNode{Kind: "root"}
	}
	return t.inspect(t.rootBox, gfx.Point{}, -1)
}

// InspectElement returns the box of the element of semantics node id with
// its subtree, as [Tree.Inspect] gives it: the same fields and the same
// absolute rects, so the node is the one the whole tree has at that place.
// An element with no box of its own (the inline content of a paragraph, a
// display: contents element, a text) gives the box of its nearest ancestor
// that has one. ErrNodeGone reports a node that is not in the last
// semantics tree or is no longer mounted; call Semantics first when the
// tree changed. Call it on the UI thread, after the last Frame.
func (t *Tree) InspectElement(id semantics.NodeID) (InspectNode, error) {
	el := t.liveElement(id)
	if el == nil {
		return InspectNode{}, fmt.Errorf("%w: %d", ErrNodeGone, id)
	}
	return t.inspectOf(el, fmt.Sprint(id), -1)
}

// inspectOf is InspectElement for el, a mounted element (what names it in
// the error).
func (t *Tree) inspectOf(el *Element, what string, depth int) (InspectNode, error) {
	for el != nil && !(el.mounted && el.kind == elemPrimitive && t.ownBox(el, false) && t.inTree(el.box)) {
		el = el.styleParent()
	}
	if el == nil || t.rootBox == nil || t.rootBox.cs == nil {
		return InspectNode{}, fmt.Errorf("%w: %s", ErrNodeGone, what)
	}
	// The box's origin is its parent's absolute one: the layout locations
	// of the ancestors, which Inspect adds going down.
	var origin gfx.Point
	for p := el.box.parent; p != nil; p = p.parent {
		origin = origin.Add(p.ld.Layout().Location)
	}
	return t.inspect(el.box, origin, depth), nil
}

func (t *Tree) inspect(b *Box, origin gfx.Point, depth int) InspectNode {
	l := b.ld.Layout()
	r := gfx.RectFromOriginSize(origin.Add(l.Location), l.Size)
	pad := l.Padding
	pad.Top, pad.Bottom = pad.Top-l.ContentShift, pad.Bottom+l.ContentShift
	n := InspectNode{
		Kind:    b.kind.String(),
		Rect:    r,
		Bounds:  t.inspectBounds(b, r),
		Margin:  edges(l.Margin),
		Border:  edges(l.Border),
		Padding: edges(pad),
		Style:   summarize(b),
	}
	if b.el == nil {
		n.Kind = "anonymous"
	} else {
		if b.portal {
			n.Kind = "portal"
		}
		if b.el.keyed {
			n.Key = fmt.Sprint(b.el.key)
		}
		if t.ins != nil {
			n.Element = t.ins.idOf(b.el)
			n.Src = t.ins.appSite(b.el).Rel()
		}
		if c := b.el.component(); c != nil {
			n.Component = c.comp.name()
		}
	}
	if b.mode == modeParagraph && b.para != nil {
		n.Text = b.para.text
		if b.para.lay != nil {
			n.Lines = b.para.lay.NumLines()
		}
		// The inline elements, those whose paragraph it is, in order.
		if b.owner != nil {
			n.Inline = t.inlineKindsOf(b.owner, b, nil)
		}
		if p := b.para; p.lay != nil && len(p.inl) > 0 {
			c := contentRect(r, l)
			p.prepare(t, max(c.Width(), 0))
			for _, f := range p.fragments() {
				if cs := p.inlineStyle(f.Inline); cs != nil {
					n.Fragments = append(n.Fragments, InspectFragment{Inline: f.Inline, Line: f.Line,
						Rect: p.fragBox(cs, &f).Translate(c.X0, c.Y0)})
				}
			}
		}
	}
	n.InlineBox = b.parent != nil && b.parent.mode == modeParagraph
	if depth == 0 {
		n.More = len(b.kids)
		return n
	}
	for _, k := range b.kids {
		n.Children = append(n.Children, t.inspect(k, r.Origin(), depth-1))
	}
	return n
}

// inspectBounds returns the painted bounds of box b (ElementRef.Bounds)
// when they are not r, its layout rect: nil otherwise. Differences under a
// thousandth of a pixel are float noise of the two ways of summing the
// offsets.
func (t *Tree) inspectBounds(b *Box, r gfx.Rect) *gfx.Rect {
	if b == t.rootBox {
		return nil
	}
	w := t.boxWindowRect(b)
	same := func(a, b float32) bool { return a-b < 1e-3 && b-a < 1e-3 }
	if same(w.X0, r.X0) && same(w.Y0, r.Y0) && same(w.X1, r.X1) && same(w.Y1, r.Y1) {
		return nil
	}
	return &w
}

// inlineKindsOf lists the inline primitives under el whose paragraph is
// para.
func (t *Tree) inlineKindsOf(el *Element, para *Box, out []string) []string {
	for _, c := range el.children {
		switch c.kind {
		case elemPrimitive:
			if c.box.inPara == para {
				out = append(out, c.box.kind.String())
				out = t.inlineKindsOf(c, para, out)
			} else if c.box.cs != nil && c.box.cs.Display == style.DisplayContents {
				out = t.inlineKindsOf(c, para, out)
			}
		case elemComponent:
			out = t.inlineKindsOf(c, para, out)
		}
	}
	return out
}

func edges(in layout.Insets) Edges {
	return Edges{Top: in.Top, Right: in.Right, Bottom: in.Bottom, Left: in.Left}
}

// drawnFamily returns the family of the Font of box b's StyleSummary.
func drawnFamily(b *Box) string {
	var lay *text.Layout
	switch {
	case b.mode == modeParagraph && b.para != nil:
		lay = b.para.lay
	case b.fld != nil:
		lay = b.fld.lay
	}
	if lay != nil {
		if f := lay.DominantFamily(); f != "" {
			return f
		}
	}
	cs := b.cs
	if b.tree != nil && b.tree.fonts != nil {
		st := cs.TextStyle()
		if f := b.tree.fonts.StyleFace(&st); f != nil {
			return f.Typeface().Family()
		}
	}
	if len(cs.Text.FontFamily) > 0 {
		return cs.Text.FontFamily[0]
	}
	return "sans-serif"
}

func summarize(b *Box) StyleSummary {
	cs := b.cs
	s := StyleSummary{
		Display: cs.Display.String(),
		Color:   cs.Text.Color.String(),
	}
	if b.el != nil {
		srcs := b.el.node.d.classes
		s.Classes = strings.Join(srcs, " ")
		for _, c := range b.classes {
			if c.Err != nil {
				s.Errors = append(s.Errors, c.Err.Error())
			}
		}
	}
	if cs.Position != style.PositionStatic {
		s.Position = cs.Position.String()
	}
	if cs.Text.Direction == text.DirectionRTL {
		s.Direction = "rtl"
	}
	dim := func(d style.Dim) string {
		if d.IsAuto() {
			return ""
		}
		return d.String()
	}
	s.Width, s.Height = dim(cs.Width), dim(cs.Height)
	s.MinWidth, s.MaxWidth = dim(cs.MinWidth), dim(cs.MaxWidth)
	if isFlexContainer(cs) {
		f := cs.FlexDirection.String()
		if cs.FlexWrap != style.FlexNoWrap {
			f += " wrap"
		}
		if cs.RowGap != (style.LP{}) || cs.ColumnGap != (style.LP{}) {
			f += fmt.Sprintf(" gap %v/%v", cs.RowGap, cs.ColumnGap)
		}
		if cs.JustifyContent != style.AlignAuto {
			f += " justify " + cs.JustifyContent.String()
		}
		if cs.AlignItems != style.AlignAuto {
			f += " items " + cs.AlignItems.String()
		}
		s.Flex = f
	}
	if isGridContainer(cs) {
		g := "cols " + cs.GridTemplateColumns.String() + " rows " + cs.GridTemplateRows.String()
		if !cs.GridTemplateAreas.IsNone() {
			g += " areas " + cs.GridTemplateAreas.String()
		}
		auto := func(ts []style.TrackSize) string {
			out := make([]string, len(ts))
			for i, t := range ts {
				out[i] = t.String()
			}
			return strings.Join(out, " ")
		}
		if len(cs.GridAutoColumns) > 0 {
			g += " auto-cols " + auto(cs.GridAutoColumns)
		}
		if len(cs.GridAutoRows) > 0 {
			g += " auto-rows " + auto(cs.GridAutoRows)
		}
		if cs.GridAutoFlow != style.GridFlowRow {
			g += " flow " + cs.GridAutoFlow.String()
		}
		if cs.RowGap != (style.LP{}) || cs.ColumnGap != (style.LP{}) {
			g += fmt.Sprintf(" gap %v/%v", cs.RowGap, cs.ColumnGap)
		}
		for _, a := range []struct {
			name string
			v    style.Align
		}{{"justify", cs.JustifyContent}, {"content", cs.AlignContent}, {"justify-items", cs.JustifyItems}, {"items", cs.AlignItems}} {
			if a.v != style.AlignAuto {
				g += " " + a.name + " " + a.v.String()
			}
		}
		s.Grid = g
	}
	if cs.GridColumn != (style.GridPlacement{}) || cs.GridRow != (style.GridPlacement{}) {
		s.GridItem = "col " + cs.GridColumn.String() + " row " + cs.GridRow.String()
	}
	if cs.FlexGrow != 0 || cs.FlexShrink != 1 || !cs.FlexBasis.IsAuto() {
		s.FlexItem = fmt.Sprintf("grow %g shrink %g basis %v", cs.FlexGrow, cs.FlexShrink, cs.FlexBasis)
	}
	if cs.BackgroundColor.A > 0 {
		s.Background = cs.BackgroundColor.String()
	}
	if len(cs.Backgrounds) > 0 {
		if s.Background != "" {
			s.Background += " "
		}
		s.Background += fmt.Sprintf("+%d image layer(s)", len(cs.Backgrounds))
	}
	family := drawnFamily(b)
	lh := ""
	switch cs.Text.LineHeight.Kind {
	case text.LineHeightScale:
		lh = fmt.Sprintf("/%g", cs.Text.LineHeight.Value)
	case text.LineHeightPx:
		lh = fmt.Sprintf("/%gpx", cs.Text.LineHeight.Value)
	}
	s.Font = fmt.Sprintf("%g %gpx%s %s", cs.Text.FontWeight, cs.Text.FontSize, lh, family)
	if a := cs.Text.TextAlign; a != 0 {
		s.TextAlign = [...]string{"start", "end", "left", "right", "center", "justify"}[min(int(a), 5)]
	}
	s.Opacity = cs.Opacity
	return s
}
