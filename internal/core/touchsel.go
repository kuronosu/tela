package core

import (
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/gesture"
	"github.com/kuronosu/tela/internal/gfx"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/style"
	"github.com/kuronosu/tela/internal/text"
	"github.com/kuronosu/tela/internal/text/edit"
)

// Selecting and editing text with a finger (ADR-410): what PointerTouch does
// where a mouse or a pen drags (textsel.go, fieldkeys.go). Chromium on Android
// and WebKit on iOS are the references; where they differ, Android's rule is
// taken for every system. The selection itself, its colors and its keys are
// those of a mouse.
//
// # Static text
//
// A long press on a word selects it (touchRecognizer): on text that a mouse
// could select, with no button, link, draggable or drag handler around it, nor
// an element with a long press of its own (OnLongPress, OnTouchLongPress, a
// context menu), whose handler is there to be found: browsers too select
// nothing when a page takes the contextmenu event. It wins over the pan of the
// scroll containers and the click, so a card with OnClick is not clicked. The
// finger may go on without lifting, which extends the selection by words.
//
// # Text fields
//
// The default action of a touch press, the focus and the caret, waits for the
// release, as in browsers, where a touch has its mouse events after it lifts:
// a finger that scrolls neither moves the focus nor drops a selection. It comes
// before pointerup, whose handlers may move the focus: a press of package
// aria's that closes a dialog does. A tap puts the caret, a double tap selects a
// word, a triple one the paragraph, and a long press selects a word (iOS moves
// the caret there, under a loupe: here its handle does). A tap where the caret
// already is shows the menu, for a paste.
//
// # Handles
//
// A selection made this way has a handle at each end, and a caret placed by a
// tap in a field with text has one, which goes after caretHandleTime. They are
// touchHandle wide, hang from the bottom of the line, and are taken in an area
// of touchArea around them. The end that a handle drags follows the finger by
// characters, keeping the distance it had to it, and may cross the other end.
// Near the edges of a scroll container, or past those of a field, it scrolls.
//
// # The menu
//
// Cut, Copy, Paste and Select All, those that apply, above the selection or
// below it. The system's where the window has one (platform.EditMenuer), else
// core's, which is also what tests see: a toolbar with buttons. It hides while
// a finger drags. The handles and the menu hide while something scrolls, and
// come back where the selection is.
//
// A tap on the selection hides or shows the menu; one elsewhere clears the
// selection, but on a button, which acts on it. Typing, a press of a mouse or a
// pen that is on neither the menu nor (a pen) a handle, or the keyboard take the
// handles away, also from the finger that drags one, and leave the selection.
//
// # Painting
//
// The handles and the menu are floating elements (floating.go) in a portal of
// the root that stays above the others and outside of every overlay: no press
// on them is outside a dialog, moves the focus or reaches the app. A drag
// changes no element: the paragraphs whose highlight changed are recorded
// again, and the float pass moves the handles.

const (
	// touchHandle is the size of a handle, and touchArea that of the area
	// around it that takes the finger, the least that the guidelines of iOS
	// give a control. touchOver is how much of it lies over the line.
	touchHandle, touchArea, touchOver = 20, 44, 8
	// caretHandleTime is how long the caret keeps its handle (Android's).
	caretHandleTime = 4 * time.Second
	// touchBelt is how near the edge of a scroll container a finger scrolls
	// it, and touchSpeed the pixels a second for each one into the belt.
	touchBelt, touchSpeed = 40, 15
	// menuCloses is how long the system takes to close its menu after a
	// command of it.
	menuCloses = 500 * time.Millisecond
	// touchWordSlack is how far from a word a long press still selects it.
	touchWordSlack = 12
	// handleSlop is how far a finger moves on a handle before it drags it.
	handleSlop = 3
	// outOfView is where what is not shown is placed.
	outOfView = -1 << 16
)

type touchMode uint8

const (
	touchNone   touchMode = iota
	touchStatic           // the selection of static text
	touchField            // the selection or the caret of field f
)

// touchSel is the touch selection of a Tree (UI thread).
type touchSel struct {
	mode touchMode
	f    *field
	// menu: it is wanted, when nothing drags or scrolls. caret: so is the
	// handle of the caret, until caretUntil.
	menu, caret bool
	caretUntil  time.Duration
	// drag is the handle that a finger has, and word the press that selected
	// a word and goes on.
	drag *handleDrag
	word *pointerState
	// scrolled is the time of the last step of an autoscroll.
	scrolled time.Duration
	// all: there is nothing more to select in the root, as of allGen, the
	// textSel.gen of a range and a tree.
	all    bool
	allGen uint64
	// ui is what the tree shows of it, check that the build has to change it,
	// and again that a frame has to look (afterFrame).
	ui    touchUI
	check bool
	again bool
	// closed is when the system closed its menu by itself.
	closed time.Duration
}

// handleDrag is a press on a handle.
type handleDrag struct {
	ps    *pointerState
	press gfx.Point
	// end is the handle, 0 for the start and the caret, and moved that the
	// press is a drag.
	end   int
	caret bool
	moved bool
}

// touchUI is what the portal of the touch selection shows: the props of its
// component.
type touchUI struct {
	handles uint8 // 1 for the caret, 2 for the ends
	left    [2]bool
	color   gfx.Color
	items   platform.EditItems
}

// touchKey is the key of the portal among the root's children.
type touchKey struct{}

// inTouchUI reports whether el is in the portal of the touch selection.
func inTouchUI(el *Element) bool {
	for ; el != nil; el = el.styleParent() {
		if el.kind == elemPrimitive && el.node.d.touchUI {
			return true
		}
	}
	return false
}

// onTouchMenu reports whether ps, of any kind, is on core's menu.
func (t *Tree) onTouchMenu(ps *pointerState) bool {
	if t.touch.ui.items == 0 {
		return false
	}
	el, _ := t.hitPointer(ps)
	return inTouchUI(el)
}

// touchShow starts the touch selection, or changes what it is of.
func (t *Tree) touchShow(mode touchMode, f *field, menu bool) {
	s := &t.touch
	s.mode, s.f, s.menu = mode, f, menu
	s.caret, s.caretUntil = true, t.scr.now+caretHandleTime
	t.requestRepaint()
}

// touchOff takes the handles and the menu away; the selection stays.
func (t *Tree) touchOff() {
	s := &t.touch
	if s.mode == touchNone {
		return
	}
	if d := s.drag; d != nil {
		t.touchLoses(d.ps)
	}
	if s.word != nil {
		t.touchLoses(s.word)
	}
	s.mode, s.f, s.menu, s.caret, s.word = touchNone, nil, false, false, nil
	s.again = t.inFrame // which ends without looking at what it asks for
	t.requestRepaint()
}

// touchLoses ends what ps does to the selection, which something else took.
func (t *Tree) touchLoses(ps *pointerState) {
	if d := t.in.fdrag; d != nil && d.ps == ps {
		t.in.fdrag = nil
	}
	if t.tsel.drag == ps {
		t.tsel.drag = nil
	}
}

// touchDrags reports whether ps drags a selection as this file does: a finger,
// or a pen on a handle.
func (t *Tree) touchDrags(ps *pointerState) bool {
	return ps.key.kind == platform.PointerTouch || t.touch.drag != nil && t.touch.drag.ps == ps
}

// ---------------------------------------------------------------------
// What shows.

// syncTouch decides what the tree shows, at the start of a frame.
func (t *Tree) syncTouch() {
	s := &t.touch
	if s.mode == touchNone && s.ui == (touchUI{}) || t.root == nil {
		return
	}
	if want := t.touchWant(); want != s.ui {
		s.check = true
		t.dirty()
	}
}

// touchWant returns what the tree has to show.
func (t *Tree) touchWant() touchUI {
	var u touchUI
	s := &t.touch
	if !t.touchValid() {
		t.touchOff()
	}
	if s.mode == touchNone || t.scrollMoving() {
		return u
	}
	a, b, ok := t.touchEnds()
	switch {
	case !ok:
	case !t.touchCollapsed():
		u.handles = 2
	case s.caret && !s.f.readOnly() && s.f.ed.RawValue() != "":
		u.handles = 1
	}
	if u.handles != 0 {
		bx := t.tsel.anchor.bx
		if s.mode == touchField {
			bx = s.f.bx
		}
		u.color, _ = t.selectionColors(paintStyle(bx))
		if u.color.A == 0 {
			u.color = selectionActiveBg
		}
		u.color.A = 1
		u.left = [2]bool{!a.rtl, b.rtl}
	}
	if !t.touchSystemMenu() {
		u.items = t.touchItems()
	}
	return u
}

// touchValid reports whether what the touch selection is of is still there: of
// static text, some that can be selected, which that behind a modal dialog
// cannot.
func (t *Tree) touchValid() bool {
	s := &t.touch
	switch s.mode {
	case touchStatic:
		return len(t.tsel.hl) > 0
	case touchField:
		return s.f.alive() && t.foc.el == s.f.el && !s.f.ed.Composing()
	}
	return true
}

func (t *Tree) touchCollapsed() bool {
	return t.touch.mode == touchField && t.touch.f.ed.Selection().IsCollapsed()
}

// scrollMoving reports whether a finger or an animation scrolls.
func (t *Tree) scrollMoving() bool {
	for _, ps := range t.in.ptrs {
		if ps.panned {
			return true
		}
	}
	for _, s := range t.scr.sets[setMoving] {
		if s.animating() {
			return true
		}
	}
	return false
}

// touchItems returns the commands of the menu, none while it hides.
func (t *Tree) touchItems() platform.EditItems {
	s := &t.touch
	if !s.menu || s.drag != nil || s.word != nil || t.scrollMoving() {
		return 0
	}
	if s.mode == touchStatic {
		if sel := &t.tsel; s.allGen != sel.gen {
			a, b, _ := t.selBounds(sel.root)
			x, y := t.selOrdered()
			s.all, s.allGen = t.cmpPos(a, x) == 0 && t.cmpPos(b, y) == 0, sel.gen
		}
		if s.all {
			return platform.EditCopy
		}
		return platform.EditCopy | platform.EditSelectAll
	}
	var items platform.EditItems
	f := s.f
	from, to, _ := f.ed.SelectionRange()
	ro := f.readOnly()
	if from < to && f.typ != fieldPassword {
		items |= platform.EditCopy
		if !ro {
			items |= platform.EditCut
		}
	}
	if !ro {
		items |= platform.EditPaste
	}
	if to-from < len(f.ed.Value()) {
		items |= platform.EditSelectAll
	}
	return items
}

// touchDeadline reports when the handle of the caret goes (NextDeadline).
func (t *Tree) touchDeadline() (time.Duration, bool) {
	s := &t.touch
	return s.caretUntil, s.caret && s.mode == touchField && s.ui.handles == 1 && s.drag == nil && !s.menu
}

func (t *Tree) tickTouch(now time.Duration) {
	if at, ok := t.touchDeadline(); ok && at <= now {
		t.touch.caret = false
		t.requestRepaint()
	}
}

// applyTouch shows the touch selection as touchWant has it, at the end of the
// build phase.
func (t *Tree) applyTouch() {
	s := &t.touch
	s.check = false
	if want := t.touchWant(); t.root != nil && want != s.ui {
		s.ui = want
		t.update(t.root, t.rootNode())
	}
}

// ---------------------------------------------------------------------
// Where things are.

// touchEnd is an end of the selection: its caret in the window, whether the
// text there is right to left, where it can be seen, and whether it is.
type touchEnd struct {
	at    gfx.Rect
	rtl   bool
	clip  gfx.Rect
	shown bool
}

func (e *touchEnd) see(clip gfx.Rect) {
	const slack = 2 // a caret at the edge of its field
	y := (e.at.Y0 + e.at.Y1) / 2
	e.clip = clip
	e.shown = !clip.Empty() && y >= clip.Y0 && y <= clip.Y1 && e.at.X0 >= clip.X0-slack && e.at.X0 <= clip.X1+slack
}

// touchEnds returns the ends of the selection as they are painted, the start
// first; both are the caret of a collapsed one.
func (t *Tree) touchEnds() (a, b touchEnd, ok bool) {
	s := &t.touch
	rect := func(c text.Caret) gfx.Rect { return gfx.Rect{X0: c.X, Y0: c.Top, X1: c.X, Y1: c.Top + c.Height} }
	area := t.contentArea()
	switch s.mode {
	case touchStatic:
		sel := &t.tsel
		if !t.posValid(sel.anchor, sel.root) || !t.posValid(sel.focus, sel.root) {
			return a, b, false
		}
		end := func(p selPos) (e touchEnd) {
			if p.bx.pcs == nil {
				return e
			}
			c := p.bx.para.lay.Caret(p.cur)
			e.at, e.rtl = t.paraToWindow(p.bx, rect(c)), c.RTL
			clip := t.clipOf(p.bx, area)
			if clipsOverflow(p.bx.pcs) {
				clip = clip.Intersect(t.clientWindowRect(p.bx))
			}
			e.see(clip)
			return e
		}
		x, y := t.selOrdered()
		return end(x), end(y), true
	case touchField:
		f := s.f
		if !f.alive() || f.bx.pcs == nil || !t.inTree(f.bx) {
			return a, b, false
		}
		lay := f.layout()
		if lay == nil {
			return a, b, false
		}
		in := t.clientWindowRect(f.bx)
		if !f.multi {
			l := f.bx.ld.Layout()
			in = t.transformUp(f.bx, contentRect(gfx.RectFromOriginSize(t.semOrigin(f.bx), l.Size), l))
		}
		clip := t.clipOf(f.bx, area).Intersect(in)
		end := func(c text.Cursor) (e touchEnd) {
			k := lay.Caret(c)
			e.at, e.rtl = t.fieldToWindow(f, rect(k)), k.RTL
			e.see(clip)
			return e
		}
		sel := f.ed.Selection()
		x, y := sel.Anchor, sel.Focus
		if cmpCur(x, y) > 0 {
			x, y = y, x
		}
		return end(x), end(y), true
	}
	return a, b, false
}

// handleAt returns the corner of handle i in the window.
func (t *Tree) handleAt(i int) gfx.Point {
	a, b, ok := t.touchEnds()
	if i == 1 {
		a = b
	}
	if !ok || !a.shown {
		return gfx.Point{X: outOfView, Y: outOfView}
	}
	p := gfx.Point{X: a.at.X0, Y: a.at.Y1}
	switch {
	case t.touch.ui.handles == 1:
		// The tip of a square on its corner.
		p.X += caretWidth/2.0 - touchHandle/2
		p.Y += touchHandle/5 + 1
	case t.touch.ui.left[i]:
		p.X -= touchHandle
	}
	return p
}

// touchMenuArea returns what the menu is for: the part of the selection that
// shows. ok is false when none does.
func (t *Tree) touchMenuArea() (gfx.Rect, bool) {
	a, b, ok := t.touchEnds()
	if !ok || a.clip.Empty() || b.clip.Empty() {
		return gfx.Rect{}, false
	}
	r := gfx.Rect{X0: min(a.at.X0, b.at.X0), X1: max(a.at.X0, b.at.X0), Y0: max(a.at.Y0, a.clip.Y0), Y1: min(b.at.Y1, b.clip.Y1)}
	if a.at.Y0 != b.at.Y0 {
		// Several lines: as wide as the text.
		r.X0, r.X1 = min(a.clip.X0, b.clip.X0), max(a.clip.X1, b.clip.X1)
		if bx := t.tsel.anchor.bx; t.touch.mode == touchStatic {
			w := t.paraToWindow(bx, gfx.Rect{X1: bx.para.lay.AlignWidth(), Y1: 1})
			r.X0, r.X1 = max(r.X0, w.X0), min(r.X1, w.X1)
		}
	}
	if r.Y1 <= r.Y0 || r.X1 < a.clip.X0 || r.X0 > a.clip.X1 {
		return gfx.Rect{}, false
	}
	return r, true
}

// placeTouchMenu is the Place function of the menu.
func placeTouchMenu(in FloatInput) FloatResult {
	const edge, gap = 8, 8
	v, a, m := in.Viewport, in.Anchor, in.Floating
	r := FloatResult{X: outOfView, Y: outOfView, HasMaxWidth: true, MaxWidth: v.Width - 2*edge}
	if a.X <= outOfView {
		return r
	}
	r.X = max(min(a.X+(a.Width-m.Width)/2, v.X+v.Width-edge-m.Width), v.X+edge)
	r.Y = a.Y - gap - m.Height
	if r.Y < v.Y+edge/2 {
		r.Y = a.Y + a.Height + touchHandle + gap
		if r.Y+m.Height > v.Y+v.Height-edge/2 {
			r.Y = v.Y + (v.Height-m.Height)/2 // over a selection that fills it
		}
	}
	return r
}

// ---------------------------------------------------------------------
// The portal.

// touchPortal builds the handles and the menu.
func touchPortal(u touchUI) Node {
	t := currentElement("touchPortal").tree
	lbl := UseLabels() // ADR-251: the menu follows the app's language
	d := &desc{kind: nodeElement, elem: style.KindDiv, portal: true, touchUI: true}
	place := func(in FloatInput) FloatResult { return FloatResult{X: in.Anchor.X, Y: in.Anchor.Y} }
	handle := func(i int, shape string) {
		d.addChild(Primitive(style.KindDiv, Key(i), Class("fixed left-0 top-0 size-[20px] pointer-events-none"),
			Floating(FloatOptions{Place: place, AnchorRect: func() Rect {
				p := t.handleAt(i)
				return Rect{X: p.X, Y: p.Y}
			}}),
			Primitive(style.KindDiv, Class("size-full rounded-full shadow-sm "+shape), Style(style.Bg(u.color)))))
	}
	switch u.handles {
	case 1:
		handle(0, "rotate-45 rounded-tl-none")
	case 2:
		for i, left := range u.left {
			if left {
				handle(i, "rounded-tr-none")
			} else {
				handle(i, "rounded-tl-none")
			}
		}
	}
	if u.items != 0 {
		kids := []Child{Key("menu"), Role("toolbar"), AriaLabel(lbl("tela.menu.edit")),
			Class("fixed left-0 top-0 flex flex-wrap w-max overflow-hidden rounded-xl border border-border bg-popover text-popover-foreground shadow-lg select-none"),
			Floating(FloatOptions{Place: placeTouchMenu, AnchorRect: func() Rect {
				r, ok := t.touchMenuArea()
				if !ok {
					return Rect{X: outOfView}
				}
				return rectOf(r)
			}})}
		for _, it := range [...]struct {
			item  platform.EditItems
			label string
		}{
			{platform.EditCut, "tela.menu.cut"}, {platform.EditCopy, "tela.menu.copy"},
			{platform.EditPaste, "tela.menu.paste"}, {platform.EditSelectAll, "tela.menu.selectAll"},
		} {
			if u.items&it.item != 0 {
				kids = append(kids, Primitive(style.KindButton, Key(it.label), FieldType("button"), TabIndex(-1),
					Class("h-11 px-3.5 text-sm font-medium whitespace-nowrap hover:bg-accent hover:text-accent-foreground active:bg-accent active:text-accent-foreground"),
					On("click", func(MouseEvent) { t.touchDo(it.item, "", false) }), Text(lbl(it.label))))
			}
		}
		d.addChild(Primitive(style.KindDiv, kids...))
	}
	return node{d}
}

// touchDo runs a command of the menu; text is what a paste inserts when the
// system gave it (given).
func (t *Tree) touchDo(item platform.EditItems, text string, given bool) {
	s := &t.touch
	if !t.touchValid() || s.mode == touchNone || s.ui.items&item == 0 && !given && !t.touchSystemMenu() {
		return
	}
	s.menu = item == platform.EditSelectAll
	t.requestRepaint()
	if s.mode == touchStatic {
		switch item {
		case platform.EditCopy:
			t.copySel()
		case platform.EditSelectAll:
			t.selectAllIn(t.tsel.root)
		}
		return
	}
	f := s.f
	switch item {
	case platform.EditCut:
		t.fieldDo(f, edit.Command{Kind: edit.Cut})
	case platform.EditCopy:
		t.fieldDo(f, edit.Command{Kind: edit.Copy})
	case platform.EditSelectAll:
		t.fieldDo(f, edit.Command{Kind: edit.SelectAll})
	case platform.EditPaste:
		switch {
		case !given:
			t.fieldPaste(f)
		case text != "" && !f.readOnly():
			t.fieldDo(f, edit.Command{Kind: edit.Paste, Text: text})
		}
	}
}

// ---------------------------------------------------------------------
// Presses.

// touchRecognizer returns the recognizer of the long press of ps on target
// that selects a word, or nil (see "Static text" at the top of touchsel.go).
func (t *Tree) touchRecognizer(ps *pointerState, target *Element) gesture.Recognizer {
	if ps.tap == nil || ps.noSelect || outermostDisabled(target) != nil {
		return nil
	}
	for el := target; el != nil; el = el.styleParent() {
		if el.kind == elemPrimitive && el.node.d.evMask&evLongPress.mask() != 0 {
			return nil // its own long press
		}
	}
	if f := textField(target); f != nil {
		return &gesture.LongPress{OnLongPress: func(gesture.Event) { t.touchFieldWord(ps, f) }}
	}
	if ok, link := canStartSel(target); !ok || link {
		return nil
	}
	if _, _, ok := t.touchWord(ps, target); !ok {
		return nil
	}
	return &gesture.LongPress{OnLongPress: func(gesture.Event) { t.touchStaticWord(ps, target) }}
}

// touchWord returns the ends of the word under ps in the static text of
// target, or beside it when the finger is on a space.
func (t *Tree) touchWord(ps *pointerState, target *Element) (a, b selPos, ok bool) {
	bx := t.geomBox(target)
	if bx == nil {
		return a, b, false
	}
	pos, ok := t.posAtPointer(t.selRoot(bx), ps)
	if !ok {
		return a, b, false
	}
	lay := pos.bx.para.lay
	p := t.paraPoint(pos.bx, ps.pos)
	w, ok := wordNear(lay, p)
	if !ok {
		return a, b, false
	}
	for _, r := range lay.SelectionRects(w, nil) {
		if r.Outset(touchWordSlack).Contains(p) {
			a, b = t.expandAll(selPos{pos.bx, w.Anchor}, selPos{pos.bx, w.Focus})
			return a, b, true
		}
	}
	return a, b, false
}

// wordNear returns the word at p, or the nearer one beside the space there.
func wordNear(lay *text.Layout, p gfx.Point) (text.Selection, bool) {
	blank := func(s text.Selection) bool { return strings.TrimSpace(lay.SelectedText(s)) == "" }
	w := lay.SelectWordAt(p.X, p.Y)
	if !blank(w) {
		return w, true
	}
	rs := lay.SelectionRects(w, nil)
	if len(rs) == 0 {
		return w, false
	}
	r := rs[0]
	l, g := lay.SelectWordAt(r.X0-1, p.Y), lay.SelectWordAt(r.X1+1, p.Y)
	if blank(l) || !blank(g) && r.X1-p.X < p.X-r.X0 {
		l = g
	}
	return l, !blank(l)
}

// touchTook ends what else the press of ps does: a long press won it.
func (t *Tree) touchTook(ps *pointerState) {
	t.in.clicks.Reset()
	ps.tap, ps.outside = nil, nil
	t.clearActive(ps)
}

func (t *Tree) touchStaticWord(ps *pointerState, target *Element) {
	t.touchTook(ps)
	t.mouseFocus(target)
	if !target.mounted {
		return
	}
	a, b, ok := t.touchWord(ps, target)
	if !ok {
		return
	}
	s := &t.tsel
	s.unit, s.ustart, s.uend = selWord, a, b
	t.setSel(t.selRoot(a.bx), a, b)
	s.drag, s.off, s.from = ps, gfx.Point{}, ps.pos
	t.touchShow(touchStatic, nil, true)
	t.touch.word = ps
}

func (t *Tree) touchFieldWord(ps *pointerState, f *field) {
	t.touchTook(ps)
	if !f.alive() || !t.fieldTake(f) {
		return
	}
	if w, ok := wordNear(f.layout(), t.fieldPoint(f, ps.pos)); ok {
		t.fieldSet(f, f.ed.Reselect(w))
		t.in.fdrag = &fieldDrag{f: f, ps: ps}
		t.touch.word = ps
	} else {
		t.fieldDoAt(f, edit.Command{Kind: edit.ClickAt}, ps.pos)
	}
	t.touchShow(touchField, f, true)
}

// touchTap is the default action of a tap of ps on target: what a mouse does
// at its press.
func (t *Tree) touchTap(ps *pointerState, target *Element) {
	s := &t.touch
	if f := textField(target); f != nil && f.alive() && outermostDisabled(target) == nil {
		focused, was := t.foc.el == target, f.ed.Selection()
		if from, to, _ := f.ed.SelectionRange(); focused && ps.clickCount == 1 && s.mode == touchField && t.inSelection(f, ps.pos, from, to) {
			t.toggleTouchMenu(ps)
			return
		}
		t.mouseFocus(target)
		t.fieldPress(ps, target, focused)
		if !f.alive() || t.foc.el != target {
			return
		}
		now := f.ed.Selection()
		if focused && ps.clickCount == 1 && s.mode == touchField && was.IsCollapsed() && was.Focus.Offset == now.Focus.Offset {
			s.caret, s.caretUntil = true, t.scr.now+caretHandleTime
			t.toggleTouchMenu(ps)
			return
		}
		t.touchShow(touchField, f, !now.IsCollapsed())
		return
	}
	t.mouseFocus(target)
	sel := &t.tsel
	if !sel.active() {
		return
	}
	if s.mode == touchStatic && t.onSel(ps.pos) {
		t.toggleTouchMenu(ps)
		return
	}
	if ps.noSelect {
		return // a press of package aria's
	}
	for el := target; el != nil; el = el.styleParent() {
		if el.kind == elemPrimitive && el.box.kind == style.KindButton {
			return
		}
	}
	t.clearSel()
}

// toggleTouchMenu shows the menu, or hides it. The system's went away with the
// press of ps, which must not show it again.
func (t *Tree) toggleTouchMenu(ps *pointerState) {
	s := &t.touch
	s.menu = !s.menu && !(s.closed != 0 && s.closed >= ps.pressed)
	t.requestRepaint()
}

// touchGrab starts the drag of the handle under ps, which e pressed, if there is
// one.
func (t *Tree) touchGrab(ps *pointerState, e platform.PointerEvent) bool {
	s := &t.touch
	if s.ui.handles == 0 || s.mode == touchNone || s.drag != nil || s.word != nil || ps.key.kind == platform.PointerMouse || !t.touchValid() {
		return false
	}
	a, b, ok := t.touchEnds()
	if !ok {
		return false
	}
	ends := [2]touchEnd{a, b}
	hit, best := -1, float32(0)
	for i := range int(s.ui.handles) {
		if !ends[i].shown {
			continue
		}
		c := t.handleAt(i).Add(gfx.Point{X: touchHandle / 2})
		c.Y = ends[i].at.Y1 + touchArea/2 - touchOver
		dx, dy := ps.pos.X-c.X, ps.pos.Y-c.Y
		if max(dx, -dx, dy, -dy) > touchArea/2 {
			continue
		}
		if d := dx*dx + dy*dy; hit < 0 || d < best {
			hit, best = i, d
		}
	}
	if hit < 0 {
		return false
	}
	t.stopFlings()
	ps.clickCount = t.in.clicks.Press(gesture.Kind(e.Kind), uint8(e.Button), gesture.Point(ps.pos), e.Time)
	ps.pressing, ps.pressed = true, e.Time
	s.drag = &handleDrag{ps: ps, press: ps.pos, end: hit, caret: s.ui.handles == 1}
	at := ends[hit].at
	off := gfx.Point{X: at.X0 - ps.pos.X, Y: (at.Y0+at.Y1)/2 - ps.pos.Y}
	if s.mode == touchStatic {
		sel := &t.tsel
		x, y := t.selOrdered()
		if hit == 0 {
			x, y = y, x
		}
		sel.unit = selChar
		t.setSel(sel.root, x, y)
		sel.drag, sel.off, sel.from = ps, off, ps.pos
	} else {
		f := s.f
		if x := f.ed.Selection(); !x.IsCollapsed() {
			from, to := x.Anchor, x.Focus
			if cmpCur(from, to) > 0 {
				from, to = to, from
			}
			if hit == 0 {
				from, to = to, from
			}
			f.ed.Reselect(text.NewSelection(from, to))
		}
		t.in.fdrag = &fieldDrag{f: f, ps: ps, off: off, caret: s.drag.caret}
	}
	t.requestRepaint()
	return true
}

// touchDragged handles an event of the finger on a handle.
func (t *Tree) touchDragged(ps *pointerState, a platform.PointerAction) {
	s := &t.touch
	d := s.drag
	switch a {
	case platform.PointerMove:
		if dx, dy := ps.pos.X-d.press.X, ps.pos.Y-d.press.Y; !d.moved && max(dx, -dx, dy, -dy) <= handleSlop {
			return
		}
		d.moved = true
		t.fieldPointerMove(ps)
		t.selPointerMove(ps)
		return
	case platform.PointerUp:
		if ps.buttons&platform.ButtonPrimary.Mask() != 0 {
			return // another button, of a pen
		}
	case platform.PointerCancel:
	default:
		return
	}
	ps.pressing = false
	s.drag = nil
	t.fieldPointerUp(ps, true)
	t.selPointerUp(ps, true)
	if ps.key.kind == platform.PointerTouch {
		delete(t.in.ptrs, ps.key)
	}
	t.requestRepaint()
	if s.mode == touchNone {
		return
	}
	s.caretUntil = t.scr.now + caretHandleTime
	tap := a == platform.PointerUp && !d.moved
	if x, _, ok := t.touchEnds(); ok && tap && s.mode == touchField && (ps.clickCount > 1 || d.caret && ps.pos.Y < x.at.Y1) {
		// On the text: the next one of a double tap, whose first one put the
		// handle under it, or one on the line.
		t.touchTap(ps, s.f.el)
		return
	}
	t.in.clicks.Reset()
	if d.moved {
		s.menu = !d.caret
	} else if tap {
		t.toggleTouchMenu(ps)
	}
}

// touchReleased ends the press of ps that selected a word.
func (t *Tree) touchReleased(ps *pointerState) {
	if s := &t.touch; s.word == ps {
		s.word = nil
		t.requestRepaint()
	}
}

// touchStep returns the seconds since the last step of an autoscroll that a
// finger does.
func (t *Tree) touchStep() float32 {
	s := &t.touch
	d := t.scr.now - s.scrolled
	s.scrolled = t.scr.now
	return float32(min(max(d, 0), 50*time.Millisecond).Seconds())
}

func times(p gfx.Point, k float32) gfx.Point {
	return gfx.Point{X: float32(p.X * k), Y: float32(p.Y * k)}
}

// ---------------------------------------------------------------------
// The menu of the system.

// touchSystemMenu reports whether the window has the menu of its system.
func (t *Tree) touchSystemMenu() bool {
	if t.wv == nil || phoneOnly == nil {
		return false
	}
	w, ok := t.wv.win.(platform.EditMenuer)
	return ok && w.HasEditMenu()
}

// syncEditMenu gives v's window the menu to show, after a frame.
func (v *winView) syncEditMenu() {
	t := v.tree
	if (t.touch.mode != touchNone || v.editing) && t.touchSystemMenu() {
		phoneOnly.menu(v)
	}
}

func (v *winView) sendEditMenu() {
	t := v.tree
	w := v.win.(platform.EditMenuer)
	m := platform.EditMenu{Items: t.touchItems(), Shown: platRect(t.contentArea())}
	r, ok := t.touchMenuArea()
	if t.touch.mode == touchNone || !ok || m.Items == 0 {
		if v.editing {
			v.editing = false
			w.SetEditMenu(nil)
		}
		return
	}
	r.Y1 = min(r.Y1+touchHandle, max(t.contentArea().Y1, r.Y1))
	if m.Area = platRect(r); v.editing && m == v.edit {
		return
	}
	v.editing, v.edit = true, m
	w.SetEditMenu(&m)
}

func platRect(r gfx.Rect) platform.Rect {
	return platform.Rect{X: r.X0, Y: r.Y0, W: max(r.Width(), 0), H: max(r.Height(), 0)}
}

var _ platform.EditMenuHandler = (*Host)(nil)

// EditMenuChosen implements platform.EditMenuHandler.
func (h *Host) EditMenuChosen(w platform.Window, item platform.EditItems, text string) {
	v := h.viewOf(w)
	if v == nil || h.cut(v, false, h.backend.Now()) || v.tree.pickSwallows() {
		return
	}
	v.chose = h.backend.Now()
	v.tree.touchDo(item, text, true)
	h.syncTextInput(v)
	h.armTimer()
	h.commitPaused()
	h.syncAccess()
}

// EditMenuClosed implements platform.EditMenuHandler.
func (h *Host) EditMenuClosed(w platform.Window) {
	v := h.viewOf(w)
	if v == nil {
		return
	}
	v.editing = false
	t := v.tree
	s := &t.touch
	// It closes for a command too, before or after it runs: Select All shows
	// it again.
	if s.menu && (v.chose == 0 || h.backend.Now()-v.chose > menuCloses) {
		s.menu, s.closed = false, h.backend.Now()
	}
	s.caretUntil = t.scr.now + caretHandleTime
	t.requestRepaint()
	h.armTimer()
}
