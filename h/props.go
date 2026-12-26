package h

import (
	"image"
	"io/fs"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
)

// Class adds Tailwind v4 classes ("flex items-center gap-4 hover:bg-white/10").
// It takes several strings and joins them with one space, skipping the
// empty ones, so a class that depends on state needs no concatenation:
//
//	tone := "text-slate-500"
//	if active {
//	    tone = "text-indigo-600 font-semibold"
//	}
//	Div(Class("flex items-center gap-2 rounded-lg px-3 py-1", tone))
//
// It may repeat on an element; the strings concatenate in order and a later
// class wins over an earlier one that sets the same property. An unknown
// class is reported in dev mode (on in development builds, see tela.App.Dev)
// with the closest valid one. For a whole prop that depends on a
// condition, If(selected, Class("ring-2")) is the form.
func Class(parts ...string) tela.Prop {
	switch len(parts) {
	case 0:
		return core.Class("")
	case 1:
		return core.Class(parts[0])
	}
	var b strings.Builder
	for _, p := range parts {
		if strings.TrimSpace(p) == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(p)
	}
	return core.Class(b.String())
}

// Style adds typed style props from package tela, for values computed in
// code:
//
//	Style(tela.Width(w), tela.Bg(tela.Hex("#1e1e2e")))
//
// They apply after the element's classes and win over them. A tela.StyleProp
// is also a child, so an element takes one directly, which is the same:
//
//	Div(tela.Width(w), tela.Bg(tela.Hex("#1e1e2e")))
func Style(props ...tela.StyleProp) tela.Prop { return core.Style(core.StyleOpsOf(props)...) }

// Key gives an element an identity among its siblings: when a list changes,
// the element with the same key keeps its state wherever it moves. k is a
// comparable value, such as an item ID: a slice, a map or a func does not
// compile, and a nil interface, or one holding a value that cannot be
// compared, panics. Elements built from data (Map) should have keys. A
// Fragment, a Portal, a Presence and tela.C, tela.CP and tela.Memo take a
// Key too; a struct component takes its key from tela.WithKey.
func Key[K comparable](k K) tela.Prop { return core.Key(k) }

// Dir sets the direction of an element and its subtree, like HTML's dir
// attribute: "rtl" lays it out right to left, "ltr" left to right, and
// "auto" takes the direction of the first strong character of its text
// (of its value for an Input or Textarea). Direction is inherited; the
// root is left to right. The value is case-insensitive and "" inherits.
//
// Under "rtl" layout mirrors like a browser's: flex rows start at the
// right, grid columns count from the right, text aligns right by default
// (text-start, text-end), paragraphs have a right-to-left base direction,
// absolutely positioned boxes take their static position from the right,
// and the logical utilities (ms-*, me-*, ps-*, pe-*, start-*, end-*,
// inset-s-*, border-s-*, rounded-s-*, rounded-ss-*, space-x-*...) use the
// right as the start side. Physical classes (ml-*, left-*, text-left)
// stay physical. The rtl: and ltr: variants test the direction:
//
//	Div(Dir("rtl"), Class("flex gap-2 ps-4 rtl:font-bold"), ...)
//
// With package i18n, the direction of the current locale:
//
//	loc := i18n.UseLocale()
//	Div(Dir(i18n.Dir(loc).String()), ...)
//
// On an inline element in text (a Span, an A, a Strong...), Dir also
// isolates the element's text from the text around it, as HTML's dir
// does (and its bdi element): text in another direction, such as a user's
// name, keeps its own order and does not reorder its neighbors:
//
//	P(Text("User "), Span(Dir("auto"), Text(name)), Text(": 3 posts"))
//
// Any other value panics in dev mode and is ignored otherwise.
func Dir(dir string) tela.Prop { return core.Dir(dir) }

// Lang sets the language of an element and its subtree, like HTML's lang
// attribute: a BCP 47 tag such as "en", "ja", "zh-Hans", "zh-TW" or
// "pt-BR". Text shapes with its language, so a pan-CJK font draws the
// Japanese, Simplified or Traditional Chinese or Korean forms of the same
// character, and its fallback takes the CJK fonts of that region first;
// text-transform follows it (Turkish dotted i):
//
//	P(Lang("ja"), Text("直骨角")) // Japanese forms
//	P(Lang("zh-Hans"), Text("直骨角")) // Simplified Chinese forms
//
// Text with no Lang above it has the app's default language: the locale
// the app chose with package i18n when it uses it (i18n.Provider sets the
// language of its children), else the user's (tela.SetDefaultLang). ""
// has no effect: the element inherits its parent's language. A tag that
// is not well formed (es_MX, with an underscore) panics in dev mode and
// is ignored otherwise.
func Lang(tag string) tela.Prop { return core.Lang(tag) }

// Src sets the image of an Img. Pass the same image.Image value on every
// build: it is converted for drawing only when another image is given.
func Src(img image.Image) tela.Prop {
	if img == nil {
		panic("h: Src(nil): pass an image.Image, for example one decoded with image.Decode")
	}
	return core.Src(img)
}

// SrcPath sets the image of an Img to a file of the file systems
// registered with tela.Assets, resolved like the url() of
// bg-[url(img/a.png)]: searched in registration order, relative to their
// roots (a leading "/" or "./" is ignored, ".." is not allowed). The file
// is decoded when first shown and cached while an element shows it; its
// format is recognized by its content: PNG, JPEG, GIF (the
// first frame), WebP or SVG. A photo is turned as its Exif data says, as in
// browsers. A missing or undecodable file shows nothing and is reported once
// in the dev log.
//
//	//go:embed img
//	var images embed.FS
//
//	func init() { tela.Assets(images) }
//
//	Img(SrcPath("img/logo.svg"), Class("h-8"))
func SrcPath(path string) tela.Prop { return core.SrcPath(path) }

// SrcBytes sets the image of an Img to encoded data: PNG, JPEG, GIF (the
// first frame), WebP or SVG, recognized by its content. The data is
// decoded once and cached by its content; passing the same slice on every
// build costs a comparison. Do not modify the slice afterwards.
func SrcBytes(data []byte) tela.Prop { return core.SrcBytes(data) }

// SrcFS sets the image of an Img to file path of fsys (an embed.FS, an
// os.DirFS...), decoded once and cached by file system and path, like
// SrcPath but without registering fsys with tela.Assets.
func SrcFS(fsys fs.FS, path string) tela.Prop {
	if fsys == nil {
		panic("h: SrcFS(nil, ...): pass a file system, such as an embed.FS or os.DirFS(\"assets\")")
	}
	return core.SrcFS(fsys, path)
}

// Tint paints the image of an Img in color c through its alpha: each
// pixel becomes c with the image's opacity (the shading is lost), for
// raster and SVG sources alike. It is how monochrome PNG icons take a
// color:
//
//	Img(SrcPath("icons/claude.png"), Tint(tela.Hex("#D97757")), Class("size-5"))
//
// An element of any kind can do the same with a CSS mask:
// Div(Class("size-5 bg-[#D97757] mask-[url(icons/claude.png)] mask-contain")).
func Tint(c tela.Color) tela.Prop { return core.Tint(c) }

// Href sets the destination of an A. Tela does not open links by itself:
// handle OnClick (with tela.OpenURL, or use router.Link). As in browsers, the A is then a link: the pointer
// shows the hand over it (cursor-pointer) unless its classes set another
// cursor.
//
// In a browser, a click with Ctrl (Command on macOS) or Shift, or with the
// middle button, does open the address, in another tab or window, unless a
// handler calls PreventDefault, and so does Enter with those keys. An OnClick of the A that takes no event does
// not run for such a click; one that takes it does, and says with
// PreventDefault that the click is its own.
func Href(url string) tela.Prop { return core.Href(url) }

// Disabled disables an element, like a disabled form control: no pointer
// handler runs on it or on its descendants, and their events do not reach
// it (its ancestors still receive them); it does not become active, and
// neither it nor its descendants can take the focus (a focused one loses
// it). Its disabled: and enabled: variants apply, as do the
// group-disabled: and peer-disabled: variants of others.
//
//	Button(Disabled(saving), Class("bg-indigo-500 disabled:opacity-50 disabled:cursor-not-allowed"),
//	    OnClick(save), Text("Save"))
func Disabled(disabled bool) tela.Prop { return core.Disabled(disabled) }

// OnClick calls handler when the element is clicked: the primary button is
// pressed and released over it or its descendants (the click goes to the
// nearest element that contains both the press and the release, as in the
// DOM), even if the pointer moved in between, unless the press became a
// drag or a long press. The event bubbles to the ancestors.
//
//	Button(OnClick(func() { setCount.Update(func(n int) int { return n + 1 }) }), Text("+1"))
//	Button(OnClick(func(e tela.MouseEvent) { menu.At(e.X, e.Y) }), Text("Open"))
//
// Every handler prop of this package (OnClick, OnKeyDown, OnChange,
// OnSubmit...) takes a func() or a func of its event type (or a named type
// of either, such as type ClickHandler func(tela.MouseEvent)): write the
// event only when the handler reads it. A nil handler panics.
//
// To keep a click from reaching the ancestors' OnClick (a delete button
// inside a clickable row), wrap the function in tela.StopPropagation,
// which every handler prop accepts: it calls e.StopPropagation() and then
// the function.
//
//	Button(OnClick(tela.StopPropagation(ctrl.Remove)), Text("Delete"))
func OnClick[F ~func() | ~func(tela.MouseEvent)](handler F) tela.Prop {
	return onEvent[tela.MouseEvent]("click", "OnClick", handler)
}

// OnDoubleClick calls handler on the second click of a double click: two
// clicks within the OS's double-click time (the Windows setting; 500 ms
// where the OS does not report one) and 5 px, as for double clicks on a
// title bar Tela draws; 300 ms and 100 px for touch. The first click is
// not delayed: OnClick runs for both, with e.ClickCount 1 and 2.
//
//	Div(OnDoubleClick(func() { setEditing.Set(true) }), Text(title))
func OnDoubleClick[F ~func() | ~func(tela.MouseEvent)](handler F) tela.Prop {
	return onEvent[tela.MouseEvent]("dblclick", "OnDoubleClick", handler)
}

// OnContextMenu calls handler when the secondary (right) button is
// released over the element, and on a Mac (the Mac flavor) when the
// primary button of a Control+click is, which then makes no click. A finger or
// a pen that stays down on the element for 500 ms calls it too, unless
// [OnLongPress] is on its path, and makes no click.
//
//	Div(OnContextMenu(func(e tela.MouseEvent) { openMenu(e.X, e.Y) }))
func OnContextMenu[F ~func() | ~func(tela.MouseEvent)](handler F) tela.Prop {
	return onEvent[tela.MouseEvent]("contextmenu", "OnContextMenu", handler)
}

// OnMouseDown calls handler when a button is pressed over the element.
//
//	Div(OnMouseDown(func(e tela.MouseEvent) {
//	    if e.Button == tela.MouseButtonMiddle {
//	        closeTab()
//	    }
//	}))
func OnMouseDown[F ~func() | ~func(tela.MouseEvent)](handler F) tela.Prop {
	return onEvent[tela.MouseEvent]("mousedown", "OnMouseDown", handler)
}

// OnMouseUp calls handler when a button is released over the element.
//
//	Div(OnMouseUp(func() { setPressed.Set(false) }))
func OnMouseUp[F ~func() | ~func(tela.MouseEvent)](handler F) tela.Prop {
	return onEvent[tela.MouseEvent]("mouseup", "OnMouseUp", handler)
}

// OnMouseMove calls handler when the pointer moves over the element.
// Moves are batched: state set here is applied once per frame.
//
//	Div(OnMouseMove(func(e tela.MouseEvent) { pos.Set(e.LocalX) }))
func OnMouseMove[F ~func() | ~func(tela.MouseEvent)](handler F) tela.Prop {
	return onEvent[tela.MouseEvent]("mousemove", "OnMouseMove", handler)
}

// OnMouseEnter calls handler when the pointer enters the element or one
// of its descendants from outside. It does not bubble.
//
//	Div(OnMouseEnter(func() { setShowTip.Set(true) }))
func OnMouseEnter[F ~func() | ~func(tela.MouseEvent)](handler F) tela.Prop {
	return onEvent[tela.MouseEvent]("mouseenter", "OnMouseEnter", handler)
}

// OnMouseLeave calls handler when the pointer leaves the element and its
// descendants. It does not bubble.
//
//	Div(OnMouseLeave(func() { setShowTip.Set(false) }))
func OnMouseLeave[F ~func() | ~func(tela.MouseEvent)](handler F) tela.Prop {
	return onEvent[tela.MouseEvent]("mouseleave", "OnMouseLeave", handler)
}

// OnPointerDown calls handler when a pointer (mouse, touch or pen) is
// pressed over the element: the first button of a mouse, the contact of a
// touch. While a touch or pen is down its events go to this element.
// e.PreventDefault() suppresses the mouse events of the press (not the
// click).
//
//	Div(OnPointerDown(func(e tela.PointerEvent) {
//	    if e.Kind == tela.PointerPen {
//	        startStroke(e.LocalX, e.LocalY)
//	    }
//	}))
func OnPointerDown[F ~func() | ~func(tela.PointerEvent)](handler F) tela.Prop {
	return onEvent[tela.PointerEvent]("pointerdown", "OnPointerDown", handler)
}

// OnPointerMove calls handler when a pointer moves over the element (or,
// for a touch or pen that pressed it, anywhere), and when a button is
// pressed or released while another is held.
//
//	Div(OnPointerMove(func(e tela.PointerEvent) { addPoint(e.LocalX, e.LocalY, e.Pressure) }))
func OnPointerMove[F ~func() | ~func(tela.PointerEvent)](handler F) tela.Prop {
	return onEvent[tela.PointerEvent]("pointermove", "OnPointerMove", handler)
}

// OnPointerUp calls handler when the last button of a pointer is released
// over the element.
//
//	Div(OnPointerUp(func() { endStroke() }))
func OnPointerUp[F ~func() | ~func(tela.PointerEvent)](handler F) tela.Prop {
	return onEvent[tela.PointerEvent]("pointerup", "OnPointerUp", handler)
}

// OnPointerCancel calls handler when the system takes a pointer away
// during a press (a touch turned into a system gesture, a lost grab):
// treat it as an aborted press, not a release.
//
//	Div(OnPointerCancel(func() { discardStroke() }))
func OnPointerCancel[F ~func() | ~func(tela.PointerEvent)](handler F) tela.Prop {
	return onEvent[tela.PointerEvent]("pointercancel", "OnPointerCancel", handler)
}

// OnPointerEnter calls handler when a pointer enters the element or one of
// its descendants. It does not bubble.
//
//	Div(OnPointerEnter(func(e tela.PointerEvent) { setHoverKind.Set(e.Kind) }))
func OnPointerEnter[F ~func() | ~func(tela.PointerEvent)](handler F) tela.Prop {
	return onEvent[tela.PointerEvent]("pointerenter", "OnPointerEnter", handler)
}

// OnPointerLeave calls handler when a pointer leaves the element and its
// descendants. It does not bubble.
//
//	Div(OnPointerLeave(func() { setHovered.Set(false) }))
func OnPointerLeave[F ~func() | ~func(tela.PointerEvent)](handler F) tela.Prop {
	return onEvent[tela.PointerEvent]("pointerleave", "OnPointerLeave", handler)
}

// OnPointerLockChange calls handler when the element gets the lock of the mouse
// that ref.RequestPointerLock asked for (true), and when the lock ends or is
// refused (false): the user pressed Escape, the window or the element lost the
// focus, the element was hidden, disabled or unmounted, the system said no. Each
// request is answered with one false, after its true if it got one. It does not
// bubble.
//
// Ask again from what the user does next, such as a click: a request from inside
// this handler does nothing while it is told false.
//
//	Canvas(draw, Ref(view), TabIndex(0),
//	    OnClick(func() { view.RequestPointerLock() }),
//	    OnPointerLockChange(func(locked bool) { setPaused.Set(!locked) }))
func OnPointerLockChange(handler func(locked bool)) tela.Prop {
	if handler == nil {
		panic("h: OnPointerLockChange(nil): pass a handler, for example OnPointerLockChange(func(locked bool) { ... })")
	}
	return core.On("pointerlockchange", handler)
}

// OnLongPress calls handler when the primary button (or a touch) stays
// pressed on the element for 500 ms without moving more than a few pixels
// (4 for a mouse, 18 for touch and pens). The press then does not click
// or drag. It goes to the innermost element with OnLongPress and does not
// bubble.
//
//	Div(OnLongPress(func(e tela.PointerEvent) { openMenu(e.X, e.Y) }), Text(name))
func OnLongPress[F ~func() | ~func(tela.PointerEvent)](handler F) tela.Prop {
	return onEvent[tela.PointerEvent]("longpress", "OnLongPress", handler)
}

// OnDragStart calls handler when a press on the element becomes a drag:
// the pointer moved more than a few pixels (4 for a mouse, 18 for touch
// and pens) before a long press. The press then does not click. Drag
// events go to the innermost element with drag handlers and do not bubble.
//
//	pos := tela.UseValue(0.0)
//	start := tela.UseRef(0.0)
//	Div(Class("size-10 rounded-full bg-indigo-500"),
//	    Style(tela.TranslateFn(func() (x, y float32) { return float32(pos.Get()), 0 })),
//	    OnDragStart(func() { start.Current = pos.Get() }),
//	    OnDrag(func(e tela.DragEvent) { pos.Set(start.Current + float64(e.OffsetX)) }),
//	)
//
// On an element with Draggable(true), the drag becomes a drag and drop
// when the handler puts data in e.DataTransfer (see [Draggable]).
func OnDragStart[F ~func() | ~func(tela.DragEvent)](handler F) tela.Prop {
	return onEvent[tela.DragEvent]("dragstart", "OnDragStart", handler)
}

// OnDrag calls handler for every move of a drag (see OnDragStart), with
// the movement since the previous one (DeltaX, DeltaY) and since the press
// (OffsetX, OffsetY). Moves are batched: state set here is applied once
// per frame.
//
//	Div(OnDrag(func(e tela.DragEvent) { pos.Update(func(p float64) float64 { return p + float64(e.DeltaX) }) }))
func OnDrag[F ~func() | ~func(tela.DragEvent)](handler F) tela.Prop {
	return onEvent[tela.DragEvent]("drag", "OnDrag", handler)
}

// OnDragEnd calls handler when a drag ends: the button is released (or the
// press cancelled). VelocityX and VelocityY give the release velocity in
// pixels per second, for flings.
//
//	Div(OnDragEnd(func(e tela.DragEvent) {
//	    if e.VelocityX > 800 {
//	        dismiss()
//	    }
//	}))
//
// After a drag and drop of a Draggable element, it runs once the target
// is done: e.DataTransfer.DropEffect is the effect the target performed
// (tela.DropMove: delete the source's copy), tela.DropNone when the drag
// was cancelled or refused.
func OnDragEnd[F ~func() | ~func(tela.DragEvent)](handler F) tela.Prop {
	return onEvent[tela.DragEvent]("dragend", "OnDragEnd", handler)
}

// OnSelectionDragStart calls handler when the user starts to drag the selected
// text from the element or from what is in it (React's onDragStart of a
// selection; [OnDragStart] is the drag of the element itself). It bubbles.
// e.DataTransfer has what the drag carries, the text and its HTML, and the
// handler may change it. e.PreventDefault() cancels the drag: the press selects
// text instead.
//
//	Div(OnSelectionDragStart(func(e tela.DragEvent) { e.PreventDefault() }), Text(terms))
func OnSelectionDragStart[F ~func() | ~func(tela.DragEvent)](handler F) tela.Prop {
	return onEvent[tela.DragEvent]("selectiondragstart", "OnSelectionDragStart", handler)
}

// Draggable makes the element the source of a drag and drop, like HTML's
// draggable attribute: when a press on it becomes a drag, its OnDragStart
// gets an empty e.DataTransfer to fill, and if the handler puts data in it
// the system carries the data, under the pointer, to a drop target in
// this window, another window of the app or another application (a file
// manager takes SetFiles, an editor SetText). The pointer belongs to the
// system until the drop: OnDrag does not run, and OnDragEnd runs once the
// target is done, with the effect it performed. The drag shows the
// element as it is on screen (e.DataTransfer.SetDragImage shows something
// else). A handler that puts no data in it, or calls e.PreventDefault(),
// keeps the press the ordinary drag gesture (OnDrag and OnDragEnd follow).
// Without Draggable, OnDragStart, OnDrag and OnDragEnd are the drag
// gesture only.
//
//	Div(Draggable(true), Class("cursor-grab active:cursor-grabbing"),
//	    OnDragStart(func(e tela.DragEvent) {
//	        e.DataTransfer.SetData("application/x-todo", item.ID)
//	        e.DataTransfer.SetText(item.Title)
//	        e.DataTransfer.EffectAllowed = tela.DropMove
//	    }),
//	    OnDragEnd(func(e tela.DragEvent) {
//	        if e.DataTransfer.DropEffect == tela.DropMove {
//	            remove(item.ID)
//	        }
//	    }),
//	    Text(item.Title),
//	)
func Draggable(draggable bool) tela.Prop { return core.Draggable(draggable) }

// OnDragEnter calls handler when a drag and drop (from this app or
// another application) moves onto the element or one of its descendants
// from outside the element under it, as HTML's dragenter: it fires on the
// element now under the drag and bubbles to its ancestors. Before the
// drop only the types are known (e.DataTransfer.Types, Has).
func OnDragEnter[F ~func() | ~func(tela.DragEvent)](handler F) tela.Prop {
	return onEvent[tela.DragEvent]("dragenter", "OnDragEnter", handler)
}

// OnDragOver calls handler while a drag and drop moves over the element or
// its descendants (when it enters, moves or the modifier keys change), as
// HTML's dragover; it bubbles. A target accepts the drop by calling
// e.PreventDefault(), else the drop is refused there. e.DataTransfer
// .DropEffect starts at the effect the system's convention picks from the
// effects the source allows and the keys held (Ctrl copies, Shift moves,
// else copy); set it to choose another:
//
//	OnDragOver(func(e tela.DragEvent) {
//	    if e.DataTransfer.Has("application/x-todo") {
//	        e.PreventDefault()
//	        e.DataTransfer.DropEffect = tela.DropMove
//	    }
//	})
//
// A custom type the handler asks about (Has) is read at the drop.
func OnDragOver[F ~func() | ~func(tela.DragEvent)](handler F) tela.Prop {
	return onEvent[tela.DragEvent]("dragover", "OnDragOver", handler)
}

// OnDragLeave calls handler when a drag and drop leaves the element under
// it: the drag moved to another element (whose OnDragEnter ran first),
// left the window or was cancelled, as HTML's dragleave; it bubbles. It
// does not run after a drop.
func OnDragLeave[F ~func() | ~func(tela.DragEvent)](handler F) tela.Prop {
	return onEvent[tela.DragEvent]("dragleave", "OnDragLeave", handler)
}

// OnDrop calls handler when a drag and drop that the element accepted
// (OnDragOver called e.PreventDefault()) is released over it or its
// descendants, as HTML's drop; it bubbles. e.DataTransfer holds the data:
//
//	OnDrop(func(e tela.DragEvent) {
//	    for _, path := range e.DataTransfer.Files() {
//	        open(path)
//	    }
//	})
//
// e.DataTransfer.DropEffect is the effect reported to the source; setting
// it to tela.DropNone tells the source the data was not taken. Unlike in
// a browser, e.PreventDefault() is not needed here.
func OnDrop[F ~func() | ~func(tela.DragEvent)](handler F) tela.Prop {
	return onEvent[tela.DragEvent]("drop", "OnDrop", handler)
}

// OnWheel calls handler when a mouse wheel turns or a touchpad scrolls
// over the element (the DOM's wheel event). The event bubbles. Unless a
// handler calls e.PreventDefault(), the nearest scrolling element (with
// overflow-auto or overflow-scroll) that can move in that direction
// scrolls, chaining to its scrolling ancestors at its edges unless it has
// overscroll-contain. With Ctrl, which the pinch of a touchpad comes with too,
// nothing scrolls: it is for zooming (see [tela.WheelEvent]).
//
//	Div(OnWheel(func(e tela.WheelEvent) {
//	    if e.Ctrl {
//	        e.PreventDefault()
//	        zoomBy(-e.DeltaY)
//	    }
//	}))
func OnWheel[F ~func() | ~func(tela.WheelEvent)](handler F) tela.Prop {
	return onEvent[tela.WheelEvent]("wheel", "OnWheel", handler)
}

// OnScroll calls handler after the element's scroll offsets changed, by
// the user or by code: at most once per frame, on the scrolling element
// itself (it does not bubble), with its offsets and sizes. To tie a style
// to the scroll position without rebuilding, use tela.UseScroll instead.
//
//	Div(Class("h-96 overflow-y-auto"), OnScroll(func(e tela.ScrollEvent) {
//	    setAtTop.Set(e.ScrollTop == 0)
//	}), rows)
func OnScroll[F ~func() | ~func(tela.ScrollEvent)](handler F) tela.Prop {
	return onEvent[tela.ScrollEvent]("scroll", "OnScroll", handler)
}
