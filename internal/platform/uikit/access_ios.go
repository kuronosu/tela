//go:build cgobindings

package uikit

import (
	"fmt"
	"reflect"
	"slices"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/internal/reader"
)

// VoiceOver (ADR-389): the view is a container of TelaElement objects, one for
// each stop and group of package reader, which answer from the last tree. As in
// Flutter's engine, what the system has no public trait for (a switch, a
// password) is read from a control of UIKit that never shows, and the field
// with the keyboard passes to the view what VoiceOver asks a text input.
//
// An object holds the ID of its node and nothing of Go's. There is one for each
// ID as long as its entry lasts, since VoiceOver knows where it is by the
// object. One that outlives its entry, because UIKit still has it, answers
// nothing.
//
// The tree is there while VoiceOver or Switch Control runs. Nothing tells of
// Voice Control, a keyboard's full access or a test, but they ask the view for
// its elements: that brings the tree too, until a while passes without a
// question.

// access is the screen reader's part of the backend.
type access struct {
	on    bool          // the app sends the tree
	runs  bool          // VoiceOver or Switch Control does
	asked time.Duration // when the view was last asked for its elements

	tree    *platform.AccessTree
	view    *reader.View
	objects map[platform.AccessID]accessObject

	at       platform.AccessID // where VoiceOver is
	touched  platform.AccessID // what it last found under a finger, and when
	touchAt  time.Duration
	scrolled bool // it scrolled, and the tree has not come yet

	due    bool // a change of layout to tell
	told   time.Duration
	button objc.ID // the UISwitch
	field  objc.ID // the UITextField
}

type accessObject struct {
	id   objc.ID
	text bool // a TelaField
}

const (
	accessRest = 30 * time.Second
	// layoutRest is the least time between two notices of a new layout: a
	// list that moves has one on each frame.
	layoutRest = 250 * time.Millisecond
	// emptyLine is a trait without a name that makes VoiceOver say "empty line"
	// at a field (flutter/flutter#52487).
	emptyLine = 0x800000000000
)

var (
	voiceOver     func() bool
	switchControl func() bool
	postAccess    func(what uint32, arg objc.ID)

	elementClass, fieldClass objc.Class
	elementNode              uintptr // the offset of its field
	textSelectors            []objc.SEL
	selAddObject             = sel("addObject:")
)

// loadAccess binds what iOS has had since long before the versions Tela runs on.
func loadAccess(bind func(fn any, name string)) {
	bind(&voiceOver, "UIAccessibilityIsVoiceOverRunning")
	bind(&switchControl, "UIAccessibilityIsSwitchControlRunning")
	bind(&postAccess, "UIAccessibilityPostNotification")
}

// accessConstant returns a number that UIKit exports, 0 for one that this
// version lacks.
func accessConstant[T uint32 | uint64](name string) T {
	p, err := purego.Dlsym(purego.RTLD_DEFAULT, name)
	if err != nil {
		return 0
	}
	return *(*T)(cptr(p))
}

// readAccess follows VoiceOver and Switch Control.
func (b *Backend) readAccess() {
	a := &b.access
	was := a.runs
	a.runs = voiceOver() || switchControl()
	if a.runs || was {
		b.setAccess(a.runs)
	}
}

func (b *Backend) setAccess(on bool) {
	w := b.open()
	if w == nil || b.metrics.Scale == 0 || b.access.on == on {
		return
	}
	b.access.on = on
	if !on {
		b.dropAccess()
	}
	b.loop.Enqueue(w, platform.AccessibilityEvent{Active: on})
	b.pump()
}

// dropAccess forgets the tree and lets its objects go.
func (b *Backend) dropAccess() {
	a := &b.access
	for _, o := range a.objects {
		send(o.id, "autorelease")
	}
	b.access = access{runs: a.runs, button: a.button, field: a.field, asked: a.asked}
}

// askAccess is a question to the view: somebody wants the tree.
func (b *Backend) askAccess() *reader.View {
	b.access.asked = b.Now()
	if !b.access.on {
		b.setAccess(true)
	}
	return b.access.view
}

// SetAccessibility: see platform.Window.
func (w *Window) SetAccessibility(u platform.AccessUpdate) {
	platform.CheckAccessUpdate(&u)
	b := w.b
	a := &b.access
	if w.Closed() || !a.on {
		return
	}
	if !a.runs && b.Now()-a.asked > accessRest {
		b.loop.Post(func() { // nobody asks anymore
			if !a.runs && b.Now()-a.asked > accessRest {
				b.setAccess(false)
			}
		})
	}
	tree, _, err := a.tree.Apply(&u)
	if err != nil {
		panic(fmt.Sprintf("uikit: SetAccessibility: %v", err))
	}
	old := a.view
	a.tree, a.view = tree, reader.New(tree)
	for id, o := range a.objects {
		if e := a.view.Entry(id); e == nil || o.text != (e.Stop && e.Editable()) {
			delete(a.objects, id)
			send(o.id, "autorelease")
		}
	}
	b.tellAccess(a.view.Since(old, a.at))
	for _, s := range u.Announcements {
		b.announce(s)
	}
}

// tellAccess posts what changed.
func (b *Backend) tellAccess(c reader.Changes) {
	a := &b.access
	if a.scrolled {
		a.scrolled = false
		postAccess(accessConstant[uint32]("UIAccessibilityPageScrolledNotification"), 0)
	}
	switch {
	case c.Screen:
		// Without an argument VoiceOver goes to the first element.
		if c.Focus == nil {
			c.Focus = a.view.Entry(a.at)
		}
		postAccess(accessConstant[uint32]("UIAccessibilityScreenChangedNotification"), b.accessObject(c.Focus))
	case c.Focus != nil:
		postAccess(accessConstant[uint32]("UIAccessibilityLayoutChangedNotification"), b.accessObject(c.Focus))
	case c.Layout:
		a.due = true
		b.syncAccess()
		return
	default:
		return
	}
	a.due, a.told = false, b.Now()
}

// syncAccess tells of a layout that changed, some time after the one before.
func (b *Backend) syncAccess() {
	a := &b.access
	if !a.due {
		return
	}
	if d := a.told + layoutRest - b.Now(); d > 0 {
		time.AfterFunc(d, b.signal)
		return
	}
	a.due, a.told = false, b.Now()
	postAccess(accessConstant[uint32]("UIAccessibilityLayoutChangedNotification"), 0)
}

// announce has VoiceOver say something: a polite one waits for what it is
// saying.
func (b *Backend) announce(s platform.Announcement) {
	attrs := send(class("NSMutableDictionary"), "dictionary")
	if key := constant("UIAccessibilitySpeechAttributeAnnouncementPriority"); key != 0 { // iOS 17
		p := constant("UIAccessibilityPriorityLow")
		if s.Assertive {
			p = constant("UIAccessibilityPriorityDefault")
		}
		send(attrs, "setObject:forKey:", p, key)
	} else if key := constant("UIAccessibilitySpeechAttributeQueueAnnouncement"); key != 0 {
		send(attrs, "setObject:forKey:", send(class("NSNumber"), "numberWithBool:", !s.Assertive), key)
	}
	text := send(send(send(class("NSAttributedString"), "alloc"), "initWithString:attributes:", nsString(s.Text), attrs), "autorelease")
	postAccess(accessConstant[uint32]("UIAccessibilityAnnouncementNotification"), text)
}

// accessObject returns the object of an entry, the view for the root and nil
// for none.
func (b *Backend) accessObject(e *reader.Entry) objc.ID {
	a := &b.access
	switch {
	case e == nil || a.view == nil:
		return 0
	case e == a.view.Root:
		return b.view
	}
	if o, ok := a.objects[e.ID]; ok {
		return o.id
	}
	o := accessObject{text: e.Stop && e.Editable()}
	c := elementClass
	if o.text {
		c = fieldClass
	}
	o.id = send(send(objc.ID(c), "alloc"), "initWithAccessibilityContainer:", b.view)
	*intAt(o.id, elementNode) = int(e.ID)
	if a.objects == nil {
		a.objects = map[platform.AccessID]accessObject{}
	}
	a.objects[e.ID] = o
	return o.id
}

// entryOf returns the entry of an object, nil when it is gone.
func (b *Backend) entryOf(self objc.ID) *reader.Entry {
	return b.access.view.Entry(platform.AccessID(*intAt(self, elementNode)))
}

// elementsOf returns the NSArray of what a container has.
func (b *Backend) elementsOf(e *reader.Entry) objc.ID {
	out := send(class("NSMutableArray"), "array")
	for _, m := range members(e) {
		out.Send(selAddObject, b.accessObject(m))
	}
	return out
}

func (b *Backend) indexIn(e *reader.Entry, object objc.ID) int {
	const notFound = 1<<63 - 1
	if !isA(object, "TelaElement") {
		return notFound
	}
	if i := slices.Index(members(e), b.entryOf(object)); i >= 0 {
		return i
	}
	return notFound
}

func (b *Backend) elementAt(e *reader.Entry, i int) objc.ID {
	if m := members(e); i >= 0 && i < len(m) {
		return b.accessObject(m[i])
	}
	return 0
}

// act asks the app for an action, which is done when it returns.
func (b *Backend) act(e platform.AccessActionEvent) {
	if w := b.open(); w != nil {
		b.loop.Enqueue(w, e)
		b.pump()
	}
}

// screenFrame turns a rectangle of the window into one of the screen.
func (b *Backend) screenFrame(r platform.Rect) cgRect {
	space := send(send(class("UIScreen"), "mainScreen"), "coordinateSpace")
	return objc.Send[cgRect](b.view, sel("convertRect:toCoordinateSpace:"),
		cgRect{X: float64(r.X), Y: float64(r.Y), W: float64(r.W), H: float64(r.H)}, space)
}

var accessTraitNames = map[accessTraits]string{
	traitButton:     "UIAccessibilityTraitButton",
	traitLink:       "UIAccessibilityTraitLink",
	traitHeader:     "UIAccessibilityTraitHeader",
	traitImage:      "UIAccessibilityTraitImage",
	traitSearch:     "UIAccessibilityTraitSearchField",
	traitStatic:     "UIAccessibilityTraitStaticText",
	traitSelected:   "UIAccessibilityTraitSelected",
	traitDisabled:   "UIAccessibilityTraitNotEnabled",
	traitAdjustable: "UIAccessibilityTraitAdjustable",
	traitUpdates:    "UIAccessibilityTraitUpdatesFrequently",
	traitTabs:       "UIAccessibilityTraitTabBar",
}

// uiTraits returns the UIAccessibilityTraits of a stop.
func (b *Backend) uiTraits(e *reader.Entry) uint64 {
	t := traitsOfStop(e)
	var out uint64
	for bit, name := range accessTraitNames {
		if t&bit != 0 {
			out |= accessConstant[uint64](name)
		}
	}
	if t&traitSwitch != 0 {
		out |= objc.Send[uint64](b.accessSwitch(), sel("accessibilityTraits"))
	}
	if t&traitField != 0 {
		a := &b.access
		if a.field == 0 {
			a.field = send(send(class("UITextField"), "alloc"), "init")
		}
		send(a.field, "setSecureTextEntry:", t&traitSecure != 0)
		out |= objc.Send[uint64](a.field, sel("accessibilityTraits"))
		if b.writes(e) {
			out |= objc.Send[uint64](b.view, sel("accessibilityTraits"))
		}
		out &^= emptyLine
	}
	return out
}

func (b *Backend) accessSwitch() objc.ID {
	a := &b.access
	if a.button == 0 {
		a.button = send(send(class("UISwitch"), "alloc"), "init")
	}
	return a.button
}

// switchWord is what VoiceOver says of a switch.
func (b *Backend) switchWord(on bool) string {
	send(b.accessSwitch(), "setOn:", on)
	return goString(send(b.access.button, "accessibilityValue"))
}

// writes reports whether e is the field that has the keyboard.
func (b *Backend) writes(e *reader.Entry) bool {
	w := b.open()
	return e != nil && w != nil && w.text != nil && b.access.tree.Focus() == e.ID
}

// hitAccess returns the object at a point of the view.
func (b *Backend) hitAccess(p cgPoint) objc.ID {
	v := b.askAccess()
	if v == nil {
		return 0
	}
	e := v.Hit(float32(p.X), float32(p.Y))
	if e == nil {
		return 0
	}
	b.access.touched, b.access.touchAt = e.ID, b.Now()
	return b.accessObject(e)
}

// arrive is VoiceOver's cursor at e. A swipe may take it to what is scrolled
// away, but what a finger found stays under it.
func (b *Backend) arrive(e *reader.Entry) {
	a := &b.access
	a.at = e.ID
	if !a.view.Shown(e) && (a.touched != e.ID || b.Now()-a.touchAt > time.Second) {
		b.act(platform.AccessActionEvent{Node: e.ID, Action: platform.AccessActionScrollIntoView})
	}
}

func (b *Backend) scrollAccess(e *reader.Entry, direction int) bool {
	to, ok := scrollDirection(direction)
	if !ok || b.access.view == nil {
		return false
	}
	for _, d := range to {
		if s := b.access.view.Scroller(e, d); s != nil {
			dx, dy, _ := s.Page(d)
			b.access.scrolled = true
			b.act(platform.AccessActionEvent{Node: s.ID, Action: platform.AccessActionScrollBy, DX: dx, DY: dy})
			return true
		}
	}
	return false
}

// escape is the reader's gesture to go back, a Z with two fingers: the Escape
// key, when the app has a use for it.
func (b *Backend) escape() (used bool) {
	w := b.open()
	h, ok := b.handler.(interface{ InputUsed() bool })
	if w == nil || !ok {
		return false
	}
	e := platform.KeyEvent{Action: platform.KeyPress, Code: platform.CodeEscape, Key: platform.KeyEscape, Time: b.Now()}
	b.loop.Enqueue(w, e)
	b.loop.Post(func() { used = h.InputUsed() })
	e.Action = platform.KeyRelease
	b.loop.Enqueue(w, e)
	b.pump()
	return used
}

// registerAccess registers the classes of the elements.
func registerAccess(register func(name, super string, protocols []string, fields []objc.FieldDef, methods []objc.MethodDef) objc.Class) {
	type def = objc.MethodDef
	elementClass = register("TelaElement", "UIAccessibilityElement", nil,
		[]objc.FieldDef{{Name: "tela_node", Type: reflect.TypeFor[int](), Attribute: objc.ReadOnly}}, []def{
			elementMethod("isAccessibilityElement", func(_ *Backend, e *reader.Entry) bool { return e.Stop }),
			elementMethod("accessibilityContainer", func(b *Backend, e *reader.Entry) objc.ID { return b.accessObject(containerOf(e)) }),
			elementMethod("accessibilityFrame", func(b *Backend, e *reader.Entry) cgRect { return b.screenFrame(e.Frame()) }),
			elementMethod("accessibilityLabel", func(_ *Backend, e *reader.Entry) objc.ID { return textOrNil(e.Label) }),
			elementMethod("accessibilityValue", func(b *Backend, e *reader.Entry) objc.ID {
				if !e.Stop {
					return 0
				}
				var on, off string
				switch e.Toggle() {
				case platform.ToggleTrue:
					on = b.switchWord(true)
				case platform.ToggleFalse:
					off = b.switchWord(false)
				}
				return textOrNil(accessValue(e, b.words, on, off, tellsExpanded()))
			}),
			elementMethod("accessibilityHint", func(b *Backend, e *reader.Entry) objc.ID {
				if !e.Stop {
					return 0
				}
				return textOrNil(b.access.view.Hint(e, b.words))
			}),
			elementMethod("accessibilityLanguage", func(b *Backend, e *reader.Entry) objc.ID {
				return textOrNil(b.access.tree.Language(e.ID))
			}),
			elementMethod("accessibilityTraits", func(b *Backend, e *reader.Entry) uint64 {
				switch {
				case e.Stop:
					return b.uiTraits(e)
				case e.Node.Role == "tablist":
					return accessConstant[uint64](accessTraitNames[traitTabs])
				}
				return 0
			}),
			// iOS 18.
			elementMethod("accessibilityExpandedStatus", func(_ *Backend, e *reader.Entry) int {
				open, ok := e.Expands()
				switch {
				case !ok:
					return 0
				case open:
					return 1
				}
				return 2
			}),
			elementMethod("accessibilityContainerType", func(_ *Backend, e *reader.Entry) int {
				if e.Stop {
					return 0
				}
				return containerType(e)
			}),
			elementMethod("accessibilityElements", func(b *Backend, e *reader.Entry) objc.ID {
				b.access.asked = b.Now()
				if e.Stop {
					return 0
				}
				return b.elementsOf(e)
			}),
			elementMethod("accessibilityElementCount", func(_ *Backend, e *reader.Entry) int {
				if e.Stop {
					return 0
				}
				return len(members(e))
			}),
			{Cmd: sel("accessibilityElementAtIndex:"), Fn: func(self objc.ID, _ objc.SEL, i int) objc.ID {
				if e := app.entryOf(self); e != nil && !e.Stop {
					return app.elementAt(e, i)
				}
				return 0
			}},
			{Cmd: sel("indexOfAccessibilityElement:"), Fn: func(self objc.ID, _ objc.SEL, object objc.ID) int {
				e := app.entryOf(self)
				if e == nil {
					e = &reader.Entry{}
				}
				return app.indexIn(e, object)
			}},
			elementMethod("accessibilityActivate", func(b *Backend, e *reader.Entry) bool {
				a, ok := stopAction(e)
				if a != 0 {
					b.act(platform.AccessActionEvent{Node: e.ID, Action: a})
				}
				return ok
			}),
			elementMethod("accessibilityIncrement", func(b *Backend, e *reader.Entry) objc.ID {
				b.act(platform.AccessActionEvent{Node: e.ID, Action: platform.AccessActionIncrement})
				return 0
			}),
			elementMethod("accessibilityDecrement", func(b *Backend, e *reader.Entry) objc.ID {
				b.act(platform.AccessActionEvent{Node: e.ID, Action: platform.AccessActionDecrement})
				return 0
			}),
			{Cmd: sel("accessibilityScroll:"), Fn: func(self objc.ID, _ objc.SEL, direction int) bool {
				e := app.entryOf(self)
				return e != nil && app.scrollAccess(e, direction)
			}},
			elementMethod("accessibilityScrollToVisible", func(b *Backend, e *reader.Entry) bool {
				b.act(platform.AccessActionEvent{Node: e.ID, Action: platform.AccessActionScrollIntoView})
				return true
			}),
			elementMethod("accessibilityPerformEscape", func(b *Backend, _ *reader.Entry) bool { return b.escape() }),
			elementMethod("accessibilityElementDidBecomeFocused", func(b *Backend, e *reader.Entry) objc.ID {
				b.arrive(e)
				return 0
			}),
			elementMethod("accessibilityElementDidLoseFocus", func(b *Backend, e *reader.Entry) objc.ID {
				if b.access.at == e.ID {
					b.access.at = 0
				}
				return 0
			}),
			// The context menu, which a finger opens by staying.
			elementMethod("accessibilityCustomActions", func(b *Backend, e *reader.Entry) objc.ID {
				if !e.Stop || b.access.view.Menu(e) == 0 {
					return 0
				}
				action := send(send(send(class("UIAccessibilityCustomAction"), "alloc"), "initWithName:target:selector:",
					nsString(b.words.Get(platform.StringAccessMenu, "Show menu")), b.accessObject(e), sel("telaMenu:")), "autorelease")
				return send(class("NSArray"), "arrayWithObject:", action)
			}),
			{Cmd: sel("telaMenu:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) bool {
				e := app.entryOf(self)
				if e == nil || app.access.view.Menu(e) == 0 {
					return false
				}
				app.act(platform.AccessActionEvent{Node: app.access.view.Menu(e), Action: platform.AccessActionShowMenu})
				return true
			}},
		})
	if elementClass == 0 {
		return
	}
	elementNode = elementClass.InstanceVariable("tela_node").Offset()

	// A field is the view's text input while it has the keyboard, and no other
	// time: the view knows one text.
	for _, m := range textMethods() {
		textSelectors = append(textSelectors, m.Cmd)
	}
	input := objc.ID(uintptr(unsafe.Pointer(objc.GetProtocol("UITextInput"))))
	writes := func(self objc.ID, cmd objc.SEL) bool {
		return slices.Contains(textSelectors, cmd) && app.writes(app.entryOf(self))
	}
	fieldClass = register("TelaField", "TelaElement", nil, nil, []def{
		{Cmd: sel("respondsToSelector:"), Fn: func(self objc.ID, cmd, asked objc.SEL) bool {
			return writes(self, asked) || objc.SendSuper2[bool](self, fieldClass, cmd, asked)
		}},
		{Cmd: sel("conformsToProtocol:"), Fn: func(self objc.ID, cmd objc.SEL, p objc.ID) bool {
			return p == input && p != 0 && app.writes(app.entryOf(self)) ||
				objc.SendSuper2[bool](self, fieldClass, cmd, p)
		}},
		{Cmd: sel("forwardingTargetForSelector:"), Fn: func(self objc.ID, _ objc.SEL, asked objc.SEL) objc.ID {
			if writes(self, asked) {
				return app.view
			}
			return 0
		}},
	})
}

// elementMethod is a method without arguments of an element, which answers
// zero once its entry is gone.
func elementMethod[T any](name string, fn func(b *Backend, e *reader.Entry) T) objc.MethodDef {
	return objc.MethodDef{Cmd: sel(name), Fn: func(self objc.ID, _ objc.SEL) T {
		if e := app.entryOf(self); e != nil {
			return fn(app, e)
		}
		var none T
		return none
	}}
}

// containerMethods are the view's: the container of all.
func containerMethods() []objc.MethodDef {
	type def = objc.MethodDef
	root := func() *reader.Entry {
		if v := app.askAccess(); v != nil {
			return v.Root
		}
		return &reader.Entry{}
	}
	return []def{
		{Cmd: sel("accessibilityElements"), Fn: func(objc.ID, objc.SEL) objc.ID { return app.elementsOf(root()) }},
		{Cmd: sel("accessibilityElementCount"), Fn: func(objc.ID, objc.SEL) int { return len(members(root())) }},
		{Cmd: sel("accessibilityElementAtIndex:"), Fn: func(_ objc.ID, _ objc.SEL, i int) objc.ID { return app.elementAt(root(), i) }},
		{Cmd: sel("indexOfAccessibilityElement:"), Fn: func(_ objc.ID, _ objc.SEL, object objc.ID) int { return app.indexIn(root(), object) }},
		// iOS 18. Before it VoiceOver looks for the element by the frames, and
		// takes the first of two that overlap.
		{Cmd: sel("accessibilityHitTest:withEvent:"), Fn: func(_ objc.ID, _ objc.SEL, p cgPoint, _ objc.ID) objc.ID {
			return app.hitAccess(p)
		}},
		{Cmd: sel("accessibilityScroll:"), Fn: func(_ objc.ID, _ objc.SEL, direction int) bool {
			return app.scrollAccess(root(), direction)
		}},
		{Cmd: sel("accessibilityPerformEscape"), Fn: func(objc.ID, objc.SEL) bool { return app.escape() }},
	}
}

func textOrNil(s string) objc.ID {
	if s == "" {
		return 0
	}
	return nsString(s)
}

// tellsExpanded reports whether VoiceOver says itself that an element is
// expanded: since iOS 18.
func tellsExpanded() bool {
	return objc.Send[bool](class("NSObject"), sel("instancesRespondToSelector:"), sel("accessibilityExpandedStatus"))
}
