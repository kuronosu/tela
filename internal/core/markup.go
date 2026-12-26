package core

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"image"
	"io"
	"io/fs"
	"reflect"
	"strconv"
	"sync/atomic"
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
	// text, "" when the app does not say: that of the machine that makes the
	// page has nothing to do with it.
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
	// Late reports that a load was not waited for to its end
	// (MarkupOptions.Context): what the page shows of it is that it loads.
	Late bool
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
	Choice *MarkupChoice
	Mark   Mark
	Option int         // 1 + the option of a select that it is the icon of (OptionIcon)
	Action *FormAction // of a Form
	Button string      // the type of a button
	For    string      // the ID a Label names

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
	Name                     string
	Sent                     string // what a form sends, which can differ from Value (OwnValue)
	Own                      bool   // the field has an OwnValue
	ReadOnly                 bool
	MaxLength, Rows          int
}

// MarkupChoice is what a checkbox, a radio or a select says.
type MarkupChoice struct {
	*Choice
	Name string // "" for one that no form sends
	// Events are those of the node without the handlers that make the choice.
	Events []string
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
	// Context is that of a request that a server answers with the page. The
	// loads that a build starts with Owner.Go (package web's) are waited for
	// up to Wait, with a context made from it, and those of UseAsync do not
	// run: what an app reads for its user is not for a server to read.
	Context context.Context
	// Sent is the form that the page is the answer to, nil for none: the
	// fields of that one have what was sent (internal/webhtml).
	Sent *SentForm
}

// SentForm is a form of a page that the browser sent, and that the page shows
// again with what is wrong in it.
type SentForm struct {
	// Key is the FormAction's, and At the place of the form among those of the
	// page with that Key.
	Key    string
	At     int
	Fields []FormField
}

// markupMode is what a tree of BuildMarkup does otherwise.
type markupMode struct {
	items int
	// loads says that the functions of UseAsync run (MarkupOptions.Wait).
	loads bool
	// ctx is the parent of the context of the loads, nil when none is to
	// start.
	ctx context.Context
	// locale is that of the visitor of the page (WithLocale).
	locale string
}

// MatchLanguages returns the app's locale for a request with an
// Accept-Language header, "" when the header does not choose it, and whether
// another header could choose another. Package i18n sets it.
var MatchLanguages func(header string) (locale string, varies bool)

type localeKey struct{}

// WithLocale returns the context (MarkupOptions.Context) of a page whose
// visitor's locale is this one.
func WithLocale(ctx context.Context, locale string) context.Context {
	return context.WithValue(ctx, localeKey{}, locale)
}

// MarkupLocale returns the locale of the page being made, "" for the app's.
func (o Owner) MarkupLocale() string {
	if o.t.markup == nil {
		return ""
	}
	return o.t.markup.locale
}

// pageLocale is the locale of the page whose build phase runs, nil for none:
// one at a time, since a build phase holds buildMu.
var pageLocale atomic.Pointer[string]

// PageLocale returns the locale of the visitor when the caller runs in the
// build of a page, or in what a canvas of it draws, and "" elsewhere: for what
// takes no Owner, such as i18n.T. Another goroutine, while the page is built,
// is told apart by its stack, which nothing looks at but then. Any goroutine.
func PageLocale() string {
	l := pageLocale.Load()
	if l == nil || !onStack(buildFramePC) {
		return ""
	}
	return *l
}

// Markup reports whether the app is only a page being made (BuildMarkup),
// where no effect runs, and returns the context for the loads that a build
// starts itself there, nil when the page waits for none.
func (o Owner) Markup() (ctx context.Context, ok bool) {
	if o.t.markup == nil {
		return nil, false
	}
	return o.t.markup.ctx, true
}

// NoteMarkup says that the component being built, in a tree of BuildMarkup,
// has a use of a program that is no effect: what a hook of package web does
// there. loading marks one that waits for something, and "" is no use. It is a
// hook.
func NoteMarkup(hook string, loading bool) {
	el, i := nextSlot(hookAsync)
	n := MarkupUse{Hook: hook, Loading: loading}
	if i < len(el.hooks) {
		el.hooks[i] = n
		return
	}
	el.hooks = append(el.hooks, n)
}

// QuietHooks says that the hooks the component calls from here on, up to
// QuietHooks(false), only keep what a page shows up to date: they are no
// reason for the page to have a program. It does nothing in an app.
func QuietHooks(on bool) {
	if currentElement("QuietHooks").tree.markup == nil {
		return
	}
	el, i := nextSlot(hookAsync)
	if i == len(el.hooks) {
		el.hooks = append(el.hooks, quietHooks(on))
	}
}

// quietHooks is the slot of QuietHooks.
type quietHooks bool

// PlaceInTree returns a short name of where the hook that calls it is: the keys
// and the positions from the root to its component, and which hook of that it
// is. It is the same in every tree with that component there, whatever mounted
// before: in a page, in the same page made again, and in the program that takes
// it over. Call it while the component mounts; it takes no slot.
func PlaceInTree() string {
	el := currentElement("PlaceInTree")
	h, n := fnv.New64a(), 0
	for _, slot := range el.hooks {
		switch slot.(type) {
		case MarkupUse, quietHooks: // only a page has them
		default:
			n++
		}
	}
	fmt.Fprint(h, n)
	for ; el.parent != nil; el = el.parent {
		scope := el.scope
		if el.parent.kind == elemComponent {
			scope = -1 // there is one result, which a page may have in a fragment with a PageNote
		}
		fmt.Fprint(h, "/", scope, ",")
		if el.keyed {
			placeKey(h, el.key, el.sub)
		} else {
			fmt.Fprint(h, el.sub)
		}
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

// placeKey writes a key, or the position sub for a pointer, which is another
// one each time.
func placeKey(w io.Writer, key any, sub int32) {
	if p, ok := key.(keyPair); ok {
		placeKey(w, p.outer, sub)
		placeKey(w, p.inner, sub)
	} else if t := reflect.TypeOf(key); t != nil && t.Kind() == reflect.Pointer {
		fmt.Fprint(w, "*", sub)
	} else {
		fmt.Fprintf(w, "%T:%#v;", key, key)
	}
}

// PageNote is a component that shows nothing and says something of the page
// that a screen is: Markup.Components has it.
type PageNote struct {
	// Nested says that the table of Route is inside the screen of another.
	Nested bool
	// Route is what a router.Routes found.
	Route PageRoute
	// Redirect is the location, "/login", that the page sends to.
	Redirect string
	// Head is what a web.Head says.
	Head PageHead
	// Has reports that there is a Head.
	Has bool
}

// PageRoute says how a table of routes matched the address.
type PageRoute uint8

// The matches of a table.
const (
	RouteNone    PageRoute = iota // the note is not of a table
	RouteFound                    // a route of the address
	RouteOpen                     // one that takes what is below it: "files/*"
	RouteMissing                  // the one for every other address, or none
)

// PageHead is what a screen says of its page (web.Head).
type PageHead struct {
	Title, Description, Image, Canonical string
	Status                               int
	NoIndex                              bool
	MaxAge                               time.Duration
}

// Build shows nothing.
func (PageNote) Build() Node { return nil }

// StartPath returns the path that a Router starts at instead of its Initial
// (Config.StartPath), "" for its own. Call it in a build.
func StartPath() string { return currentElement("StartPath").tree.app().startPath }

// BuildMarkup mounts root in a tree of its own and returns its markup.
func BuildMarkup(root Node, cfg Config, opts MarkupOptions) *Markup {
	if cfg.IDPrefix == "" {
		cfg.IDPrefix = "t"
	}
	t := NewTree(cfg)
	t.markup = &markupMode{items: opts.Items, loads: opts.Wait > 0 && opts.Context == nil}
	if opts.Wait > 0 {
		parent := opts.Context
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithCancel(parent)
		defer cancel() // no effect does it
		t.markup.ctx = ctx
	}
	if opts.Context != nil {
		t.markup.locale, _ = opts.Context.Value(localeKey{}).(string)
	}
	t.SetViewport(opts.Size)
	if opts.Scale > 0 {
		t.SetScale(opts.Scale)
	}
	t.Mount(root)
	defer t.Unmount()
	late := false
	switch {
	case opts.Wait <= 0:
	case opts.Context != nil:
		late = !t.awaitMarkup(opts.Wait)
	case t.AsyncInFlight() || t.hasAsync(t.root):
		t.Settle()
		t.AwaitAsync(opts.Wait)
	}
	b := &markupBuilder{t: t, of: map[*Element]*MarkupNode{}, scale: opts.Scale}
	b.out = &Markup{Parser: t.parser, Lang: cmp.Or(t.markup.locale, chosenLang()), Late: late}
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

// maxMarkupBuilds bounds the builds of awaitMarkup: a screen whose loads
// start others without end is sent as it is then.
const maxMarkupBuilds = 100

// awaitMarkup builds the tree again, without a layout, with what its loads
// answer, until none is in flight, which it reports, or limit passes.
func (t *Tree) awaitMarkup(limit time.Duration) (all bool) {
	woke := make(chan struct{}, 1)
	t.SetWake(func() {
		select {
		case woke <- struct{}{}:
		default:
		}
	})
	defer t.SetWake(nil)
	late := time.NewTimer(limit)
	defer late.Stop()
	for builds := 0; builds < maxMarkupBuilds; {
		// Before the updates: a load ends after its answer is queued.
		busy := t.AsyncInFlight()
		t.ApplyUpdates()
		if len(t.buildQ) > 0 || t.updatesQueued() {
			t.buildPhase()
			builds++
			continue
		}
		if !busy {
			return true
		}
		select {
		case <-woke: // an answer, or the end of a load (asyncEnded)
		case <-late.C:
			return false
		case <-t.markup.ctx.Done():
			return false
		}
	}
	return false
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
	case *GameInput:
		return hookGameInput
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
	quiet := quietHooks(false)
	for _, h := range el.hooks {
		if _, ok := h.(*schemeSlot); ok {
			b.out.ReadsScheme = true
		}
		if q, ok := h.(quietHooks); ok {
			quiet = q
			continue
		}
		if u, ok := h.(MarkupUse); ok { // NoteMarkup
			if u.Component = name; u.Hook != "" {
				b.out.Uses = append(b.out.Uses, u)
			}
			continue
		}
		if k := programHook(h); k != 0 && !bool(quiet) {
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
	n.States = ariaStates(d.aria) | style.StateEnabled
	if d.disabled {
		n.States ^= style.StateDisabled | style.StateEnabled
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
	n.Mark, n.Option = d.mark, d.option
	var shown style.StateFlags
	n.Choice, shown = d.choice.markup(el)
	n.States |= shown
	if fp := d.fp; fp != nil {
		n.For, n.Action = fp.forID, fp.action
	}
	if f := el.box.fld; f != nil {
		fp := f.props()
		n.Field = &MarkupField{Name: fp.name, Value: f.ed.RawValue(), Sent: f.sentValue(), Own: fp.sent != nil, Placeholder: fp.placeholder, ReadOnly: fp.readOnly,
			MaxLength: fp.maxLength, Rows: fp.rows}
		if !f.multi {
			n.Field.Type = fieldTypeNames[f.typ]
		}
		if f.typ == fieldPassword {
			n.Field.Value, n.Field.Sent = "", "" // a page is not the place of a secret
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
	num("aria-colcount", a.colCount)
	num("aria-colindex", a.colIndex)
	num("aria-colspan", a.colSpan)
	num("aria-rowspan", a.rowSpan)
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
