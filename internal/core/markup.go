package core

import (
	"image"
	"io/fs"
	"strconv"
	"time"

	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/gfx/raster"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/internal/style"
)

// The markup of a tree (ADR-352): what internal/webhtml writes as HTML.
// BuildMarkup mounts a node once, with every hook at its first value, and
// returns the primitives and the texts that its components rendered, with
// the props that HTML has a place for. No effect runs, but for the loads of
// UseAsync when they are waited for, and nothing is laid out, so it needs no
// fonts. The exceptions are canvases: what they draw depends on their size.
//
// The result shares nothing that changes with the tree, which is unmounted.

// Markup is the content of a tree.
type Markup struct {
	// Root is the root element, whose classes are Config.RootClass.
	Root *MarkupNode
	// Parser compiled the classes, and Lang is the language of the root's
	// text.
	Parser *style.Parser
	Lang   string
	// Uses are the hooks that do or show something only while a program
	// runs: effects, goroutines, timers, and what reads the window.
	Uses []MarkupUse
	// ReadsScheme reports that a component read the color scheme: what it
	// rendered may be for Config's only.
	ReadsScheme bool
	// Components are the values of the struct components, in tree order.
	Components []any
}

// MarkupUse is one hook of a component.
type MarkupUse struct {
	Hook      string // "UseEffect"
	Component string // "example.com/app.Clock"
	// Loading marks a UseAsync whose function has not returned.
	Loading bool
}

// MarkupNode is an element or, with Text, a text.
type MarkupNode struct {
	IsText bool
	Text   string

	Kind     style.Kind
	Children []*MarkupNode
	// Component is the nearest component that rendered it, for messages.
	Component string
	// Portal marks a layer over the window: its children are shown above
	// everything else, wherever it is in the tree.
	Portal bool
	// Floating marks an element that the program places next to another.
	Floating bool

	Classes []*style.Classes
	Props   []style.Op
	Dir     style.Dir // its own direction, "auto" resolved
	Lang    string
	Scheme  style.Scheme
	// States are those that do not change without a program: the structural
	// ones (first:, odd:), disabled:, read-only: and aria-*.
	States style.StateFlags

	ID, Href, TestID           string
	Tab                        int
	HasTab, AutoFocus          bool
	Disabled, Inert, Draggable bool
	// Role is the explicit role, the first valid of a list; ListItem marks
	// an item of a VirtualList.
	Role     string
	ListItem bool
	// Attrs are the aria-* attributes and alt, in a fixed order; Refs those
	// whose value is the id of other elements.
	Attrs []MarkupAttr
	Refs  []MarkupRef
	// Events are the events with a handler: "click", "keydown".
	Events []string

	Field  *MarkupField
	Button string // the type of a button
	For    string // the ID a Label names

	Icon   string // the SVG document of an Icon
	Image  *MarkupImage
	Tint   *gfx.Color
	Canvas *image.RGBA // what a canvas drew, at MarkupOptions.Scale
	// Rest is, in a VirtualList's content, the estimated height in pixels of
	// the items that were not built, and Items how many they are.
	Rest  float32
	Items int
	// Bounds is the box in the window, with MarkupOptions.Layout.
	Bounds gfx.Rect
}

// MarkupAttr is an attribute.
type MarkupAttr struct{ Name, Value string }

// MarkupRef is an attribute that names other elements.
type MarkupRef struct {
	Name string
	To   []*MarkupNode
}

// MarkupField is what an Input or a Textarea says.
type MarkupField struct {
	Type, Value, Placeholder string
	ReadOnly                 bool
	MaxLength, Rows          int
}

// MarkupImage is the source of an Img: one of its fields.
type MarkupImage struct {
	Path  string // with FS, a file of it; else of the registered assets
	FS    fs.FS
	Bytes []byte
	Image image.Image
}

// MarkupOptions are the options of BuildMarkup.
type MarkupOptions struct {
	// Size is the window that hooks and canvases see.
	Size gfx.Size
	// Items is how many items of a VirtualList are built.
	Items int
	// Scale is the scale of the canvases' pictures.
	Scale float32
	// Wait is how long the loads of UseAsync are waited for; 0 leaves them
	// loading.
	Wait time.Duration
	// Layout lays the tree out, with the fonts of the Config, for the
	// Bounds of the nodes, at scale 1: tests compare them with a browser's.
	Layout bool
}

// markupMode is what a tree of BuildMarkup does otherwise.
type markupMode struct {
	items int
	// loads says that the functions of UseAsync run (MarkupOptions.Wait).
	loads bool
}

// StartPath returns the path that a Router starts at instead of its Initial
// (Config.StartPath), "" for its own. Call it in a build.
func StartPath() string { return currentElement("StartPath").tree.app().startPath }

// BuildMarkup mounts root in a tree of its own and returns its markup.
func BuildMarkup(root Node, cfg Config, opts MarkupOptions) *Markup {
	if cfg.IDPrefix == "" {
		cfg.IDPrefix = "t"
	}
	t := NewTree(cfg)
	t.markup = &markupMode{items: opts.Items, loads: opts.Wait > 0}
	t.SetViewport(opts.Size)
	if opts.Scale > 0 {
		t.SetScale(opts.Scale)
	}
	t.Mount(root)
	defer t.Unmount()
	if opts.Wait > 0 && t.hasAsync(t.root) {
		t.Settle()
		t.AwaitAsync(opts.Wait)
	}
	b := &markupBuilder{t: t, of: map[*Element]*MarkupNode{}, scale: opts.Scale}
	b.out = &Markup{Parser: t.parser, Lang: t.cx.Lang}
	b.out.Root = b.primitive(t.root, "")
	for _, r := range b.refs {
		for _, el := range r.els {
			if n := b.of[el]; n != nil {
				r.to(n)
			}
		}
	}
	if len(b.canvases) > 0 {
		t.Settle()
		for _, c := range b.canvases {
			c.node.Canvas = canvasPicture(c.el.box, t.scale)
		}
	}
	if opts.Layout {
		t.SetScale(1) // lines of text round to device pixels
		t.Settle()
		for el, n := range b.of {
			n.Bounds = t.elemBounds(el)
		}
	}
	return b.out
}

// hasAsync reports whether a component below el loads with UseAsync.
func (t *Tree) hasAsync(el *Element) bool {
	for _, h := range el.hooks {
		if _, ok := h.(loader); ok {
			return true
		}
	}
	for _, c := range el.children {
		if t.hasAsync(c) {
			return true
		}
	}
	return false
}

// canvasPicture rasterizes what the canvas of b drew, nil for nothing.
func canvasPicture(b *Box, scale float32) *image.RGBA {
	if b.med == nil || b.med.drawing == nil || b.cs == nil {
		return nil
	}
	l := b.ld.Layout()
	w := l.Size.W - l.Border.Left - l.Border.Right - l.Padding.Left - l.Padding.Right
	h := l.Size.H - l.Border.Top - l.Border.Bottom - l.Padding.Top - l.Padding.Bottom
	const side = 8192 // of a picture, in pixels
	pw, ph := int(w*scale+0.5), int(h*scale+0.5)
	if pw <= 0 || ph <= 0 || pw > side || ph > side {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, pw, ph))
	raster.Render(img, b.med.drawing, raster.Options{Scale: scale})
	return img
}

type markupBuilder struct {
	t        *Tree
	out      *Markup
	of       map[*Element]*MarkupNode
	refs     []markupPending
	canvases []markupCanvas
	scale    float32
}

type markupPending struct {
	els []*Element
	to  func(*MarkupNode)
}

type markupCanvas struct {
	el   *Element
	node *MarkupNode
}

// loader is the slot of a UseAsync, whatever its type.
type loader interface{ asyncLoading() bool }

func (s *asyncSlot[T]) asyncLoading() bool { return s.loading }

// programHook returns the kind of the hook of slot when it does something
// only in a program that runs: work after the first frame, and what follows
// the window or the layout. 0 is none of them.
func programHook(slot any) hookKind {
	switch s := slot.(type) {
	case loader:
		return hookAsync
	case *effectSlot:
		return s.kind
	case *intervalSlot:
		if k := s.kind(); k != hookTimeout { // aria's: its handlers start it
			return k
		}
	case *boundsFollow:
		return hookBounds
	case *sizeFollow:
		return hookSize
	case *windowUse:
		return hookWindow
	case *windowSlot:
		return hookWindowSpec
	case *Texture:
		return hookTexture
	}
	return 0
}

// children appends the nodes of the children of el, those of a component in
// its place.
func (b *markupBuilder) children(el *Element, comp string, out []*MarkupNode) []*MarkupNode {
	for _, c := range el.children {
		if !c.mounted || c.tree != b.t {
			continue
		}
		switch c.kind {
		case elemText:
			out = append(out, &MarkupNode{IsText: true, Text: c.text, Component: comp})
		case elemPrimitive:
			if !c.node.d.chrome {
				out = append(out, b.primitive(c, comp))
			}
		case elemComponent:
			name := comp
			if c.prov == nil && !c.comp.presence {
				name = c.comp.name()
				b.component(c, name)
			}
			out = b.children(c, name, out)
		}
	}
	return out
}

// component notes what component el, of the given name, needs of a program.
func (b *markupBuilder) component(el *Element, name string) {
	if el.comp.mode == compStruct {
		b.out.Components = append(b.out.Components, el.comp.props)
	}
	for _, h := range el.hooks {
		if _, ok := h.(*schemeSlot); ok {
			b.out.ReadsScheme = true
		}
		if k := programHook(h); k != 0 {
			l, ok := h.(loader)
			b.out.Uses = append(b.out.Uses, MarkupUse{Hook: k.String(), Component: name, Loading: ok && l.asyncLoading()})
		}
	}
}

func (b *markupBuilder) primitive(el *Element, comp string) *MarkupNode {
	t, d := b.t, el.node.d
	n := &MarkupNode{Kind: el.box.kind, Component: comp, Portal: d.portal, Floating: d.float != nil,
		Props: d.props, Dir: t.styleDir(el), Lang: styleLang(el), Scheme: styleScheme(d.scheme),
		ID: d.id, Href: d.href, TestID: d.testID, Tab: int(d.tabIndex), HasTab: d.hasTab, AutoFocus: d.autoFocus,
		Disabled: d.disabled, Inert: d.inert, Draggable: d.draggable}
	b.of[el] = n
	n.States = ariaStates(d.aria)
	if d.disabled {
		n.States |= style.StateDisabled
	}
	if d.disabled || !n.Kind.IsTextField() || d.fp != nil && d.fp.readOnly {
		n.States |= style.StateReadOnly
	}
	for _, s := range exitClasses(el) {
		n.Classes = append(n.Classes, t.parser.Compile(s))
	}
	for _, e := range d.events {
		n.Events = append(n.Events, e.Name)
	}
	if n.Kind == style.KindButton {
		n.Button = buttonType(d)
	}
	if fp := d.fp; fp != nil {
		n.For = fp.forID
	}
	if f := el.box.fld; f != nil {
		fp := f.props()
		n.Field = &MarkupField{Value: f.ed.RawValue(), Placeholder: fp.placeholder, ReadOnly: fp.readOnly,
			MaxLength: fp.maxLength, Rows: fp.rows}
		if !f.multi {
			n.Field.Type = fieldTypeNames[f.typ]
		}
		if f.typ == fieldPassword {
			n.Field.Value = "" // a page is not the place of a secret
		}
	}
	b.media(el, n)
	b.aria(el, n)
	if v := d.virt; v != nil {
		n.ListItem = v.role == virtItem
		if v.role == virtContent && v.vl != nil {
			vl := v.vl
			if n.Items = vl.sizes.len() - vl.hi - 1; n.Items > 0 {
				n.Rest = float32(vl.sizes.total() - vl.sizes.offset(vl.hi+1))
			}
		}
	}
	n.Children = b.children(el, comp, nil)
	setStructure(n.Children)
	return n
}

// setStructure adds the structural states of the elements among kids.
func setStructure(kids []*MarkupNode) {
	count, i := 0, 0
	for _, k := range kids {
		if !k.IsText {
			count++
		}
	}
	for _, k := range kids {
		if k.IsText {
			continue
		}
		s := style.StateOdd // the first is odd
		if i%2 == 1 {
			s = style.StateEven
		}
		if i == 0 {
			s |= style.StateFirst
		}
		if i == count-1 {
			s |= style.StateLast
		}
		if count == 1 {
			s |= style.StateOnly
		}
		k.States |= s
		i++
	}
}

func (b *markupBuilder) media(el *Element, n *MarkupNode) {
	d := el.node.d
	switch {
	case d.src != nil:
		n.Image = &MarkupImage{Image: d.src}
	case d.img != nil:
		if p := d.img.Pix(); len(p) > 0 {
			w, h := d.img.Width(), d.img.Height()
			n.Image = &MarkupImage{Image: &image.RGBA{Pix: p, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}}
		}
	}
	m := d.media
	if m == nil {
		return
	}
	if m.hasTint {
		c := m.tint
		n.Tint = &c
	}
	switch m.src.kind {
	case srcPath:
		n.Image = &MarkupImage{Path: m.src.path}
	case srcBytes:
		n.Image = &MarkupImage{Bytes: m.src.data}
	case srcFS:
		n.Image = &MarkupImage{FS: m.src.fsys, Path: m.src.path}
	case srcIcon:
		n.Icon = m.src.icon
	}
	if m.draw != nil {
		b.canvases = append(b.canvases, markupCanvas{el, n})
	}
}

// ref adds an attribute with the ids of the elements of refs.
func (b *markupBuilder) ref(n *MarkupNode, name string, refs ...*elemRef) {
	var els []*Element
	for _, r := range refs {
		if r != nil && r.el != nil && r.el.mounted {
			els = append(els, r.el)
		}
	}
	if len(els) == 0 {
		return
	}
	i := len(n.Refs)
	n.Refs = append(n.Refs, MarkupRef{Name: name})
	b.refs = append(b.refs, markupPending{els, func(to *MarkupNode) { n.Refs[i].To = append(n.Refs[i].To, to) }})
}

// aria sets the role and the aria-* attributes of the props of el.
func (b *markupBuilder) aria(el *Element, n *MarkupNode) {
	a := el.node.d.aria
	if a == nil {
		return
	}
	add := func(name, value string) {
		if value != "" {
			n.Attrs = append(n.Attrs, MarkupAttr{name, value})
		}
	}
	toggle := func(name string, v semantics.Toggle) {
		if v != semantics.ToggleUnset {
			add(name, v.String())
		}
	}
	num := func(name string, v int32) {
		if v != 0 {
			add(name, strconv.Itoa(int(v)))
		}
	}
	n.Role, _ = semantics.ParseRole(a.role)
	if a.hasAlt {
		n.Attrs = append(n.Attrs, MarkupAttr{"alt", a.alt})
	}
	label := a.label
	if a.labelFn != nil {
		label = a.labelFn()
	}
	add("aria-label", label)
	b.ref(n, "aria-labelledby", a.labelledBy...)
	b.ref(n, "aria-describedby", a.describedBy)
	add("aria-description", a.desc)
	if a.hidden {
		add("aria-hidden", "true")
	}
	toggle("aria-checked", a.checked)
	toggle("aria-pressed", a.pressed)
	toggle("aria-selected", a.selected)
	toggle("aria-expanded", a.expanded)
	toggle("aria-disabled", a.disabled)
	toggle("aria-required", a.required)
	toggle("aria-readonly", a.readOnly)
	toggle("aria-busy", a.busy)
	toggle("aria-invalid", a.invalid)
	add("aria-sort", a.sort)
	add("aria-current", a.current)
	num("aria-level", a.level)
	num("aria-rowcount", a.rowCount)
	num("aria-rowindex", a.rowIndex)
	if w := a.w; w != nil {
		add("aria-haspopup", w.hasPopup)
		b.ref(n, "aria-controls", w.controls)
		b.ref(n, "aria-activedescendant", w.activeDesc)
		if w.modal {
			add("aria-modal", "true")
		}
		if w.multi {
			add("aria-multiselectable", "true")
		}
		add("aria-orientation", w.orientation)
		add("aria-autocomplete", w.autoComplete)
	}
	if x := a.x; x != nil {
		add("aria-live", x.live)
		toggle("aria-atomic", x.atomic)
		add("aria-keyshortcuts", x.keyShortcuts)
		num("aria-posinset", x.posInSet)
		num("aria-setsize", x.setSize)
	}
	r := a.rng
	if a.nowFn != nil {
		r.Now, r.HasNow = a.nowFn(), true
	}
	if r.HasMin {
		add("aria-valuemin", jsNumberString(r.Min))
	}
	if r.HasMax {
		add("aria-valuemax", jsNumberString(r.Max))
	}
	if r.HasNow {
		add("aria-valuenow", jsNumberString(r.Now))
	}
	vt := a.valueText
	if a.textFn != nil {
		vt = a.textFn()
	}
	add("aria-valuetext", vt)
}
