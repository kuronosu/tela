# Events

Events follow the DOM and React. A handler is a function that receives the
event **by value**; the event's methods control what happens next. Handlers
are props of package `h`: `OnClick`, `OnKeyDown`, `OnDrag`...

```go
func Toggle() tela.Node {
	open, setOpen := tela.UseState(false)

	return Div(Class("rounded-xl border p-4"),
		OnClick(func(e tela.MouseEvent) {
			e.StopPropagation() // an ancestor's OnClick does not run
			setOpen.Set(!open)
		}),
		IfElse(open, Text("Open"), Text("Closed")),
	)
}
```

Every handler prop panics when its handler is `nil`, with a message that shows
the right call.

To stop an event from reaching the ancestors' handlers without reading it, wrap
the function in [`tela.StopPropagation`](https://pkg.go.dev/github.com/kuronosu/tela#StopPropagation), which every handler prop accepts:

```go
Div(OnClick(openRow),
	Button(OnClick(tela.StopPropagation(remove)), Text("Delete")), // openRow does not run
)
Div(OnKeyDown(tela.StopPropagation(closeDialog)))
```

It calls `e.StopPropagation()` and then the function. A handler that stops
the event only sometimes takes the event and calls `e.StopPropagation()`
itself. (The press hook of the `aria` package stops propagation by
default, as React Aria does.)

## How events travel

- A pointer event's **target** is the topmost element under the pointer as
  painted, inside the clips and transforms of its ancestors, skipping
  `pointer-events-none` and invisible elements.
- Events **bubble** from the target to the root, calling each ancestor's
  handler. `StopPropagation()` stops that. `OnMouseEnter`, `OnMouseLeave`,
  `OnPointerEnter`, `OnPointerLeave`, `OnLongPress`, `OnPointerLockChange`,
  `OnDragStart`, `OnDrag`, `OnDragEnd` and `OnScroll` do not bubble.
- A [`Disabled`](https://pkg.go.dev/github.com/kuronosu/tela/h#Disabled) element and its descendants receive no pointer events.
- `PreventDefault()` cancels Tela's default action for the event (the focus
  move of Tab, the scroll of a wheel notch, the text a key types). Which
  default each event has is listed on its handler.
- After every discrete event (presses, releases, clicks, drag start and end,
  long press), pending state updates are applied and components rebuilt before
  the next event, so two clicks before a frame see each other's updates.
  Continuous events (moves, drag moves) are batched: state set there is applied
  once per frame.

## Handlers and their events

| Area | Handlers | Event |
|---|---|---|
| Mouse | [`OnClick`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnClick) [`OnDoubleClick`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnDoubleClick) [`OnContextMenu`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnContextMenu) [`OnMouseDown`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnMouseDown) [`OnMouseUp`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnMouseUp) [`OnMouseMove`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnMouseMove) [`OnMouseEnter`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnMouseEnter) [`OnMouseLeave`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnMouseLeave) | [`tela.MouseEvent`](https://pkg.go.dev/github.com/kuronosu/tela#MouseEvent) |
| Pointer (mouse, touch, pen) | [`OnPointerDown`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnPointerDown) [`OnPointerMove`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnPointerMove) [`OnPointerUp`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnPointerUp) [`OnPointerCancel`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnPointerCancel) [`OnPointerEnter`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnPointerEnter) [`OnPointerLeave`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnPointerLeave) [`OnLongPress`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnLongPress) | [`tela.PointerEvent`](https://pkg.go.dev/github.com/kuronosu/tela#PointerEvent) |
| Lock of the mouse | [`OnPointerLockChange`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnPointerLockChange) | `bool`: see [Games and cameras](#games-and-cameras) |
| Drag | [`OnDragStart`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnDragStart) [`OnDrag`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnDrag) [`OnDragEnd`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnDragEnd) [`OnSelectionDragStart`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnSelectionDragStart) | [`tela.DragEvent`](https://pkg.go.dev/github.com/kuronosu/tela#DragEvent) |
| Keyboard | [`OnKeyDown`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnKeyDown) [`OnKeyUp`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnKeyUp) | [`tela.KeyboardEvent`](https://pkg.go.dev/github.com/kuronosu/tela#KeyboardEvent) |
| Focus | [`OnFocus`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnFocus) [`OnBlur`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnBlur) | [`tela.FocusEvent`](https://pkg.go.dev/github.com/kuronosu/tela#FocusEvent) |
| Wheel and scroll | [`OnWheel`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnWheel) [`OnScroll`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnScroll) | [`tela.WheelEvent`](https://pkg.go.dev/github.com/kuronosu/tela#WheelEvent), [`tela.ScrollEvent`](https://pkg.go.dev/github.com/kuronosu/tela#ScrollEvent) |
| Text fields and forms | [`OnChange`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnChange) [`OnBeforeInput`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnBeforeInput) [`OnCompositionStart`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnCompositionStart) [`OnCompositionUpdate`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnCompositionUpdate) [`OnCompositionEnd`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnCompositionEnd) [`OnSelect`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnSelect) [`OnSubmit`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnSubmit) | see [Forms and Text Input](Forms-and-Text-Input) |

Every handler takes a `func()` or a func of its event type, so write the
event only when the handler reads it (about four handlers in five do not):

```go
Button(OnClick(func() { setCount.Update(func(n int) int { return n + 1 }) }), Text("+1"))
Div(OnMouseMove(func(e tela.MouseEvent) { pos.Set(e.LocalX) }))
```

A nil handler panics, naming both shapes. [`tela.Toggle`](https://pkg.go.dev/github.com/kuronosu/tela#Toggle)`(setOpen)` is a
ready-made `func()` that flips a `bool` state with `Update`, so two clicks
that land in one frame both count: `OnClick(tela.Toggle(setOpen))`.

The fields and methods of the event types are listed in
[API-Reference-tela](API-Reference-tela#types); the common ones are below.

## Mouse and pointer

Pointer events fire for every pointer: mouse, touch and pen. Mouse events are
the compatibility view of the primary pointer, in the DOM order: pointerdown,
mousedown, pointerup, mouseup, click.

| Field | Meaning |
|---|---|
| `X`, `Y` | Position in the window, in logical pixels |
| `LocalX`, `LocalY` | Position relative to the border box of the element whose handler runs (the content box of a [canvas](Canvas#events-and-hit-testing)) |
| `Button`, `Buttons` | The button that changed ([`tela.MouseButtonLeft`](https://pkg.go.dev/github.com/kuronosu/tela#MouseButtonLeft), [`tela.MouseButtonRight`](https://pkg.go.dev/github.com/kuronosu/tela#MouseButtonRight), [`tela.MouseButtonMiddle`](https://pkg.go.dev/github.com/kuronosu/tela#MouseButtonMiddle)...) and the set held; `e.Buttons.Has(tela.MouseButtonLeft)` |
| `Shift`, `Ctrl`, `Alt`, `Meta` | Modifier keys (`Meta` is the Windows, Command or Super key) |
| `ClickCount` | 1 for a click, 2 for the second click of a double click |
| `Kind`, `PointerID`, `Pressure`, `IsPrimary` | On a `PointerEvent`: [`tela.PointerMouse`](https://pkg.go.dev/github.com/kuronosu/tela#PointerMouse), [`tela.PointerTouch`](https://pkg.go.dev/github.com/kuronosu/tela#PointerTouch) or [`tela.PointerPen`](https://pkg.go.dev/github.com/kuronosu/tela#PointerPen), and the pointer's identity. `Pressure` is 0.5 while a button is held and 0 otherwise: the force of a pen or a finger is not read |

```go
func Tab(title string, closeTab func()) tela.Node {
	return Div(Class("rounded-t-lg px-4 py-2 hover:bg-slate-100"),
		OnMouseDown(func(e tela.MouseEvent) {
			if e.Button == tela.MouseButtonMiddle {
				closeTab()
			}
		}),
		OnContextMenu(func(e tela.MouseEvent) { openMenu(e.X, e.Y) }),
		Text(title),
	)
}

func openMenu(x, y float32) {}
```

`OnDoubleClick` runs on the second click of a double click: two clicks within
5 px and the system's double-click time (500 ms where the system does not
report one), or 100 px and 300 ms for touch. The first click is not delayed,
so `OnClick` runs for both.

## Keyboard

Key events go to the focused element and bubble; with nothing focused they go
to the outermost element of the window's content. A [`tela.KeyboardEvent`](https://pkg.go.dev/github.com/kuronosu/tela#KeyboardEvent) has:

- `Key`, the **logical** key: what it means with the active layout and
  modifiers. A [`tela.KeyName`](https://pkg.go.dev/github.com/kuronosu/tela#KeyName) is either a named key ([`tela.KeyEnter`](https://pkg.go.dev/github.com/kuronosu/tela#KeyEnter),
  [`tela.KeyEscape`](https://pkg.go.dev/github.com/kuronosu/tela#KeyEscape), [`tela.KeyArrowDown`](https://pkg.go.dev/github.com/kuronosu/tela#KeyArrowDown)...) or the character the key types
  (`"a"`, `"A"`, `" "`). `Ctrl` does not change it: Ctrl+S has Key `"s"`.
- `Code`, the **physical** key (a [`tela.KeyCode`](https://pkg.go.dev/github.com/kuronosu/tela#KeyCode)), whatever the layout: [`tela.CodeKeyS`](https://pkg.go.dev/github.com/kuronosu/tela#CodeKeyS),
  [`tela.CodeKeyW`](https://pkg.go.dev/github.com/kuronosu/tela#CodeKeyW)... Use it for positions (WASD) and `Key` for meanings
  (Ctrl+Z).
- `Location` ([`tela.KeyLocationLeft`](https://pkg.go.dev/github.com/kuronosu/tela#KeyLocationLeft), [`tela.KeyLocationRight`](https://pkg.go.dev/github.com/kuronosu/tela#KeyLocationRight),
  [`tela.KeyLocationNumpad`](https://pkg.go.dev/github.com/kuronosu/tela#KeyLocationNumpad)), `Repeat`, and `Shift`, `Ctrl`, `Alt`, `Meta`.
- `CmdOrCtrl()`, the platform's shortcut modifier: Command (`Meta`) on a Mac,
  `Ctrl` elsewhere, like React Aria's isCtrlKeyPressed. Write shortcuts with it
  so Cmd+S saves on a Mac and Ctrl+S elsewhere. Mouse, pointer, wheel and drag
  events have it too.

```go
func Editor(save, closeEditor func()) tela.Node {
	return Div(TabIndex(0), Class("p-4 outline-none"),
		OnKeyDown(func(e tela.KeyboardEvent) {
			switch {
			case e.Key == tela.KeyEscape:
				closeEditor()
			case e.CmdOrCtrl() && e.Code == tela.CodeKeyS:
				e.PreventDefault()
				save()
			}
		}),
		Text("Press Ctrl+S (Cmd+S on a Mac) to save, Esc to close"),
	)
}
```

After the handlers, Tela runs the default actions unless one called
`PreventDefault`: Tab and Shift+Tab move the focus through the focusable
elements; Enter on a focused `Button` clicks it on keydown, Space on keyup.
Typed text reaches text fields, which report it with `OnChange`.

## Focus

A [`Button`](https://pkg.go.dev/github.com/kuronosu/tela/h#Button) and the text fields are focusable. Any other element, an `A` link included, becomes focusable with [`TabIndex`](https://pkg.go.dev/github.com/kuronosu/tela/h#TabIndex):
`TabIndex(0)` puts it in the Tab order in tree order, `TabIndex(-1)` makes it
focusable by click and by code only. Disabled and hidden elements are not
focusable. [`AutoFocus`](https://pkg.go.dev/github.com/kuronosu/tela/h#AutoFocus) focuses an element when it first appears. A press of the
primary button focuses the nearest focusable element under the pointer, and
blurs the focused one otherwise.

[`OnFocus`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnFocus) and [`OnBlur`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnBlur) **bubble**, like React's: a container's `OnFocus` also
runs when a descendant gains the focus, which makes "focus within" logic easy.
The `focus:`, `focus-visible:` and `focus-within:` [variants](Styling#variants)
style the focused element.

```go
func Combo() tela.Node {
	editing, setEditing := tela.UseState(false)
	return Div(
		OnFocus(func(tela.FocusEvent) { setEditing.Set(true) }),
		OnBlur(func(tela.FocusEvent) { setEditing.Set(false) }),
		Class("rounded-lg border p-2 focus-within:ring-2 focus-within:ring-indigo-500"),
		Input(AriaLabel("Name")),
		If(editing, Span(Class("text-xs text-slate-500"), Text("editing"))),
	)
}
```

To move the focus from code, attach an [`tela.ElementRef`](https://pkg.go.dev/github.com/kuronosu/tela#ElementRef) with [`Ref`](https://pkg.go.dev/github.com/kuronosu/tela/h#Ref) and call
`Focus()`; see [Hooks](Hooks#handles-on-elements-useelementref).

## Drag

A press that moves farther than a few pixels (4 for a mouse, 18 for touch and
pen) before a long press becomes a drag, and does not click. Drag events go to
the innermost element with drag handlers. A [`tela.DragEvent`](https://pkg.go.dev/github.com/kuronosu/tela#DragEvent) carries `DeltaX` and
`DeltaY` (since the previous event), `OffsetX` and `OffsetY` (since the press,
so an element moved by them follows the pointer exactly) and `VelocityX`,
`VelocityY` in pixels per second (meaningful at the end, for flings).

Moving an element by repainting only is the job of [`tela.TranslateFn`](https://pkg.go.dev/github.com/kuronosu/tela#TranslateFn) with a
[`UseValue`](Hooks#observable-values-usevalue); no component builds while the
card follows the pointer:

```go
type Offset struct{ X, Y float32 }

func DraggableCard() tela.Node {
	offset := tela.UseValue(Offset{})
	start := tela.UseRef(Offset{})

	return Div(Class("w-48 rounded-xl bg-white p-6 shadow-lg"),
		Style(tela.TranslateFn(func() (x, y float32) {
			p := offset.Get()
			return p.X, p.Y
		})),
		OnDragStart(func(tela.DragEvent) { start.Current = offset.Latest() }),
		OnDrag(func(e tela.DragEvent) {
			offset.Set(Offset{start.Current.X + e.OffsetX, start.Current.Y + e.OffsetY})
		}),
		OnDragEnd(func(e tela.DragEvent) {
			if e.VelocityX > 800 {
				// a fling to the right
			}
		}),
		Text("Drag me"),
	)
}
```

The board view of `examples/dashboard` uses this to move cards between columns.

These three handlers are the drag *gesture*: they move something inside the
window and never involve the OS. To carry data to another element, another window
or another application (a file manager, an editor), use HTML's model instead:
`Draggable(true)` on the source and `OnDragEnter`, `OnDragOver`, `OnDragLeave` and
`OnDrop` on the target. They share `tela.DragEvent`, whose `DataTransfer` is nil in
the gesture. See [Desktop Integration](Desktop-Integration#drag-and-drop).

## Long press

[`OnLongPress`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnLongPress) runs when the primary button (or a touch) stays pressed for
500 ms without moving more than a few pixels (4 for a mouse, 18 for touch and
pen). The press then does not click or drag. It goes to the innermost element
with the handler and does not bubble.

A long press of a finger or a pen also opens a context menu: it calls the
`OnContextMenu` of the element, or of the first one around it that has it, where
none has an `OnLongPress`.

```go
func Item(name string) tela.Node {
	return Div(OnLongPress(func(e tela.PointerEvent) { showMenu(e.X, e.Y) }), Text(name))
}

func showMenu(x, y float32) {}
```

In a test, hold the button with `telatest.Delay` or advance the manual clock;
see [Testing](Testing#the-clock).

## Wheel

[`OnWheel`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnWheel) observes a wheel notch or a touchpad scroll (DOM signs: positive
`DeltaY` scrolls down; a notch is 53 pixels, and Shift turns a vertical notch
horizontal). Unless a handler calls `PreventDefault()`, the nearest scrolling
element scrolls:

```go
func Zoomable(zoom *tela.Value[float32]) tela.Node {
	return Div(OnWheel(func(e tela.WheelEvent) {
		if e.Ctrl { // Ctrl and the wheel, or a pinch of the touchpad
			e.PreventDefault()
			turn := min(max(e.DeltaY, -25), 25) // a notch is a large one
			zoom.Update(func(z float32) float32 { return z * float32(math.Exp(float64(-turn)/100)) })
		}
	}))
}
```

With Ctrl nothing scrolls. A **touchpad's pinch** comes as these events on every
platform, as in browsers: `Ctrl` is true, whatever keys are held, and `DeltaY` is
small, so that `math.Exp(-DeltaY/100)` is how much it grows. Linux needs a
compositor with `zwp_pointer_gestures_v1`, or an X server with XInput 2.4. In a
browser the page zooms, unless a handler calls `PreventDefault()`.

## Games and cameras

A loop that draws frames asks what is down now, instead of waiting for events.
[`tela.UseGameInput`](https://pkg.go.dev/github.com/kuronosu/tela#UseGameInput) gives it the
mouse, the keys and the gamepads of an element: `Read`, once a frame and from any
goroutine, returns what happened since the last one.

```go
func Game() tela.Node {
	view := tela.UseElementRef()
	in := tela.UseGameInput(view)
	player := tela.UseRef(ship{})
	playing, setPlaying := tela.UseState(false)

	return Div(Class("relative h-full"),
		Canvas(func(c *tela.Canvas) {
			player.Current.step(in.Read(), float32(c.Delta.Seconds()))
			player.Current.draw(c)
			c.RequestFrame()
		}, Ref(view), TabIndex(0), AriaLabel("Level"), Class("size-full"),
			OnClick(view.RequestPointerLock),
			OnPointerLockChange(setPlaying.Set)),
		If(!playing, P(Class("pointer-events-none absolute inset-x-0 top-4 text-center"), Text("Click to play"))))
}

type ship struct {
	x, y, angle float32
	shots       int
}

func (s *ship) step(f tela.GameFrame, dt float32) {
	pad := f.Pad(0) // the first gamepad; without one, everything at rest
	x := f.Keys.Axis("KeyA", "KeyD") + pad.LeftX
	y := f.Keys.Axis("KeyW", "KeyS") + pad.LeftY
	if l := float32(math.Hypot(float64(x), float64(y))); l > 1 {
		x, y = x/l, y/l // two keys, or a key and the stick, are not faster
	}
	s.x += x * 200 * dt
	s.y += y * 200 * dt
	s.angle += f.Mouse.MovementX*0.005 + pad.RightX*3*dt
	if f.Mouse.Locked && f.Mouse.Pressed(tela.MouseButtonLeft) || pad.Pressed(tela.GamepadRightTrigger) {
		s.shots++
		pad.Rumble(0.2, 0.6, 80*time.Millisecond)
	}
}

func (s *ship) draw(c *tela.Canvas) {
	c.FillText(fmt.Sprint("Shots: ", s.shots), 8, 20)
	c.Translate(c.Width/2+float64(s.x), c.Height/2+float64(s.y))
	c.Rotate(float64(s.angle))
	c.MoveTo(0, -16)
	c.LineTo(10, 12)
	c.LineTo(-10, 12)
	c.Fill()
}
```

The size of the view is the canvas's, `c.Width` and `c.Height`. For what a click
does once, as the tool of an editor, `OnClick` is enough.

### Three questions

A key, a button of the mouse and one of a gamepad answer the same three:

| Method | It is true |
|---|---|
| `Down` | While it is down. A tap that began and ended between two frames counts for one, so none is missed |
| `Pressed` | In the frame after it was pressed, once: a key that repeats is not pressed again |
| `Released` | In the frame after the user let it go. When the view loses the focus or the gamepad goes, nothing is down and nobody released it, so Alt+Tab does not shoot |

`Axis` is two keys, or two buttons, as a stick: -1, 0 or 1. `Used` says that the user
is using the device, to show the keys or the buttons of the gamepad.

- **Keys** go by their place: `"KeyW"` is the same key in every layout. They count
  while the view, or something in it, has the focus, so give it a `TabIndex`.
- **The keys that the loop asks for are the game's** while the view itself has the
  focus: Space and the arrows do not scroll the page, and Tab stays in a game that
  reads it. The others, and the shortcuts with Ctrl, Alt or Meta, work as always.
  Ctrl+S is also S to the loop.
- **Buttons of the mouse** count when they are pressed on the view while it has the
  focus or the lock; the click that gives it the focus counts too.
- **A loop that rests** needs no handlers. A canvas whose draw function calls `Read`
  is drawn again when there is something new, without `RequestFrame`. Its
  `c.Delta` is 0 in that first draw, so what a key moves by the time starts in the
  next. A loop in a goroutine, for a scene that
  [another renderer draws](Hooks#external-textures-usetexture), rests in
  `in.Wait(ctx)`.
- **Handlers** get the same events, after the loop's state has them.

### The mouse, and its lock

`f.Mouse.X` and `Y` are where the pointer is in the view, and `MovementX` and
`MovementY` how far the mouse moved while a button that was pressed on the view is
down, or while the view has the mouse locked. So a drag turns a camera without a
lock, and a pointer that passes over it does nothing. `WheelX` and `WheelY` are the
wheel's pixels, and `Notches` its whole notches, to go through a list one by one.

`RequestPointerLock` on an [`ElementRef`](Hooks#handles-on-elements-useelementref) gives
the mouse to the element, with the names of the web: the pointer is hidden and
stays where it is, every event of the mouse is the element's, and there is no edge to
stop at.

- **The answer comes later**, to `OnPointerLockChange`: `true`, or `false` when the
  system refuses, as without the window's focus, or says nothing in a second.
- **The user can always leave:** the first Escape releases the mouse and does
  nothing else; the app does not see it. `ExitPointerLock`, the element or the window
  losing the focus, and the element unmounting, hidden, disabled or behind a modal end
  the lock too, each with one `false`. After Escape, or when the window lost the focus, a
  request is refused until the user presses a key or a button in the window.
- **While it is locked** a press clicks but starts no drag, and nothing is hovered or
  left. A finger does what it always does; one that focuses another element ends the
  lock.
- **The click that asks for the lock** comes while `f.Mouse.Locked` is still false, and
  is over when it is true: shoot only while `Locked`. The buttons are up again when the
  lock ends.

Without a lock the `MovementX` and `MovementY` of a `MouseEvent` are the distance
from the pointer's move before, as in the DOM.

### Gamepads

`f.Pad(0)` is the first gamepad, and one keeps its number while it is connected.
Without one it is at rest and `Rumble` does nothing, so no check is needed;
`Connected` and `Name` are for the user.

- **Sticks and triggers:** `LeftX`, `LeftY`, `RightX` and `RightY` go from -1 to 1, right
  and down positive as the mouse, and `LeftTrigger` and `RightTrigger` from 0 to 1, with
  their dead zones applied.
- **Buttons go by their place,** as their letters change with the make:
  [`tela.GamepadSouth`](https://pkg.go.dev/github.com/kuronosu/tela#GamepadSouth) is A on an Xbox
  gamepad and the cross on a PlayStation's. The sticks and the triggers are buttons too,
  for a menu: `"LeftStickUp"` is down from half of the way.
- **`Rumble(low, high, d)`** runs the heavy and the light motor for 5 seconds at most.
- **They count while the window has the focus,** whatever has it inside, so Start works
  before anybody clicks. The system's are opened at the app's first call of `Pad`.

Which gamepads work on each system is in [Platform Support](Platform-Support), and
[Testing](Testing#actions) has a mouse, held keys and a gamepad for the tests.

## Fingers

On a touch screen a finger scrolls the containers around what it touches, and in
a browser the page around the app too, whose zoom two fingers change. Tailwind's
`touch-*` classes say what an element keeps for itself:

| Class | A finger on the element |
|---|---|
| `touch-none` | Scrolls and zooms nothing: a map, a drawing |
| `touch-pan-y`, `touch-pan-x` | Scrolls that way only; the element has the other way: a carousel |
| `touch-pan-up`, `-down`, `-left`, `-right` | Starts a scroll towards that side only |
| `touch-pinch-zoom` | Zooms the page with another finger; adds to the ones above |
| `touch-auto`, `touch-manipulation` | The default. Nothing in Tela zooms with a double tap |

As in CSS, an element and its ancestors up to the container that scrolls all have
to allow it, and all of them for the page. An element whose finger scrolls
something gets `OnPointerCancel`. The app sees each finger as a pointer with its
own `PointerID`, so two that zoom are two `OnPointerMove`:

```go
Div(Class("touch-none"), OnPointerDown(down), OnPointerMove(move), OnPointerUp(up), OnPointerCancel(up), OnWheel(zoom))
```

A finger selects text as in the browser of a phone:

- A long press selects the word under it, and moving on selects more. In an
  element with `OnLongPress`, `OnContextMenu`, `h.Draggable` or a drag handler, in
  a link and in a button it does what they do.
- Two handles move the ends of the selection, and a menu has Cut, Copy, Paste and
  Select All. A tap in a field puts the caret there, with a handle of its own,
  and a double tap selects a word.
- The focus and the caret of a finger wait until it goes up, so a scroll that
  begins on a field moves neither: `OnFocus` and `OnBlur` run then.

While a finger is down nothing is hovered, until the mouse moves again. In tests,
`App.Finger` puts a finger down.

[`OnScroll`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnScroll) is covered in [Scrolling and VirtualList](Scrolling-and-VirtualList).

## See also

- [Accessibility](Accessibility): the same elements, seen by assistive
  technologies and tests.
- `telatest` simulates all of these with real events: [`App.Click`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Click),
  [`App.Hover`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Hover), [`App.Drag`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Drag), [`App.Press`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Press),
  [`App.Finger`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Finger), [`App.PinchAt`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.PinchAt),
  [`App.TouchpadPinchAt`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.TouchpadPinchAt).
