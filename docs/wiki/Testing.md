# Testing

`telatest` tests Tela UIs **without a window**. It mounts a tree in a headless
window (Tela's real pipeline, with a window that is a record in memory), drives
it with real pointer and key events, finds elements by role and text like
Playwright, waits automatically, and compares pixels with goldens. Nothing
needs a display or a browser, and the pixels are the same on every platform.

```go
package counter_test

import (
	"testing"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/telatest"
)

func Counter() tela.Node { return tela.C(counter) }

func counter() tela.Node {
	count, setCount := tela.UseState(0)
	return Div(Class("flex flex-col items-start gap-4 p-6"),
		H1(Class("text-3xl font-bold"), Textf("Count: %d", count)),
		Button(Class("rounded-lg bg-indigo-500 px-4 py-2 text-white"),
			OnClick(func(tela.MouseEvent) { setCount.Set(count + 1) }),
			Text("Increment")),
	)
}

func TestCounter(t *testing.T) {
	app := telatest.Mount(t, Counter(), telatest.Size(400, 300))

	app.Click(telatest.ByRole("button", "Increment"))

	app.ExpectText("Count: 1")
	app.ExpectAria(`
		- 'heading "Count: 1" [level=1]'
		- button "Increment"
	`)
	app.Golden("counter.png") // testdata/counter.png; TELA_UPDATE=1 writes it
}
```

## Mounting

[`telatest.Mount`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Mount) shows a node in a headless window and returns an [`telatest.App`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App).
The window starts focused, and the app is unmounted when the test ends,
running the cleanups of its effects. Options configure it:

| Option | Does |
|---|---|
| [`telatest.Size`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Size)(w, h) | Logical window size (default 800x600) |
| [`telatest.Scale`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Scale) | Display scale; goldens are `w*scale` by `h*scale` pixels |
| [`telatest.Dark`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Dark) | The system prefers dark: `dark:` classes apply |
| [`telatest.ColorScheme`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#ColorScheme)(s) | The app's color scheme, like `tela.App.ColorScheme` (`tela.Light`, `tela.Dark`, `tela.System`) |
| [`telatest.Theme`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Theme)(t) | The app's [theme](Theming): `telatest.Theme(kit.Theme())` for a screen of `kit` |
| [`telatest.ReducedMotion`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#ReducedMotion) | The system asks for reduced motion |
| [`telatest.ClassicScrollbars`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#ClassicScrollbars), [`telatest.InstantScroll`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#InstantScroll), [`telatest.EdgeToEdge`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#EdgeToEdge), [`telatest.RootClass`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#RootClass) | The `tela.App` fields of the same name |
| [`telatest.WithInsets`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#WithInsets)(in) | The bars, cutouts and keyboard of a phone over the window: `telatest.Insets{Top: 47, Bottom: 34}`. `App.SetInsets` changes them, as when the keyboard comes in. See [The safe area of a phone](Styling#the-safe-area-of-a-phone) |
| [`telatest.NoDev`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#NoDev) | Turns dev mode off, to test what a release build does. Apps run in dev mode by default: a dev error (an unknown class) **fails the test** at the action that triggered it, a dev panic (an unknown role, a hook outside its component) fails it like any panic, and a dev warning (a list without keys, dependencies that cannot be compared...) is a test log line. `TELA_DEV=1` or `TELA_DEV=0` overrides the option. |
| [`telatest.AllowDev`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#AllowDev) | Substrings of dev errors that do not fail the test |
| [`telatest.Timeout`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Timeout) | How long waits last before failing (default 5 s of wall-clock time) |
| [`telatest.Debug`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Debug), [`telatest.DebugClock`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#DebugClock) | Debug overlays drawn into screenshots; see [CLI](CLI#debug-overlays) |
| [`telatest.CheckDamage`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#CheckDamage) | Compares every frame with a full rendering (for tests of rendering) |
| [`telatest.URL`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#URL)(path) | Runs the app at an address, as in a browser: `app.URL()`, `BrowserBack` and `BrowserForward` follow the [router](Routing) |

The sections below have the options of what they are about.

[`telatest.MountFunc`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#MountFunc)(t, fn) is `Mount(t, tela.C(fn))`, for a test
that mounts a function (a closure written in the test, or the private
function of a component). To mount a component with a public wrapper, as
above, pass the wrapper's result: `Mount(t, Counter())`.

An `App` is used from the goroutine of its test. State setters and `tela.Post`
may be called from any goroutine. In parallel tests each app gets the functions posted
from its test's goroutine and from its `UseGo` goroutines; one that posts from another
(a `go` statement, a `time.AfterFunc`) belongs in a test that is not parallel.

## Locators

A [`telatest.Locator`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Locator) describes an element by what a user or an assistive
technology sees, resolved against the semantics tree **each time** it is used,
so it keeps working when the app rebuilds. Hidden elements are never matched.

| Constructor | Matches |
|---|---|
| [`telatest.ByRole`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#ByRole)(role, name) | The role (explicit with `h.Role` or implicit) and, if `name` is not empty, exactly that accessible name |
| [`telatest.ByText`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#ByText)(text) | The deepest elements whose text contains `text`, case-insensitively; add [`telatest.Exact`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Exact) for the whole text |
| [`telatest.ByClass`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#ByClass)(classes...) | Elements with all those Tailwind classes. An escape hatch that ties the test to the styling |
| [`telatest.ByTestID`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#ByTestID)(id) | The element with that `h.TestID(id)`, like `data-testid`: for elements a user cannot name (a card, a chart). The id is never part of the aria snapshot or of what assistive technologies see |

Narrow a locator with [`Locator.Filter`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Locator.Filter) (with [`telatest.HasText`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#HasText) or
[`telatest.HasClass`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#HasClass)) and [`Locator.Nth`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Locator.Nth) (0 is the first, -1 the last).

An action needs a locator to match **exactly one** element (strictness, as in
Playwright). When it matches none or several, the test fails with the aria
snapshot and the closest names:

```go
func TestLocators(t *testing.T) {
	app := telatest.Mount(t, Counter())

	app.Click(telatest.ByRole("button", "Increment"))
	app.Click(telatest.ByText("increment"))                   // case-insensitive
	app.Click(telatest.ByText("Increment", telatest.Exact())) // the whole text
	app.Click(telatest.ByRole("button", "").Nth(0))           // the only button

	app.ExpectCount(telatest.ByRole("button", ""), 1)
	app.ExpectText("Count: 4")
}
```

## Actions

Actions act like a user. The pointer ones move the pointer to the element's
center and send real pointer events through hit-testing and the gesture arena
(hover and `:active` states, focus on press, click counts, drags); the keyboard
ones send key events to the focused element.

| Action | Does |
|---|---|
| [`App.Click`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Click), [`App.DoubleClick`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.DoubleClick) | Press and release the primary button; `Click(l, telatest.Delay(d))` holds it for `d` of app time (a long press of the mouse); `Click(l, telatest.Right())` presses the secondary button instead, so `h.OnContextMenu` runs and a `kit.ContextMenu` opens (Playwright's `click({button: 'right'})`); `Click(l, telatest.Modifiers("Shift"))` holds keys during the click (`click({modifiers})`; `"ControlOrMeta"` follows `PlatformKeys`), and also drags |
| [`App.Tap`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Tap), [`App.LongPress`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.LongPress) | A finger on the element: `Tap` is a touch press and release (a click from a touch pointer); `LongPress` holds the touch past the long-press threshold (500 ms of app time), so `h.OnLongPress` runs and a context menu opens, as it does for touch and pen only |
| [`App.Finger`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Finger) | A finger moved by hand, with `Down`, `Move`, `Up` and `Cancel`; several may be down at once. A move takes a frame, so lifting it after some moves flings a list |
| [`App.PinchAt`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.PinchAt)(x, y, scale), [`App.TouchpadPinchAt`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.TouchpadPinchAt)(x, y, scale) | Two fingers on the window, for the app's pointer events; two on the touchpad, which are turns of the wheel with `Ctrl` |
| [`App.Hover`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Hover) | Moves the pointer onto the element so `hover:` and `group-hover:` apply |
| [`App.Focus`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Focus) | Focuses the element, like `focus()` |
| [`App.Scroll`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Scroll) | Scrolls the wheel over the element by `(dx, dy)` pixels, like a touchpad |
| [`App.Drag`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Drag), [`App.DragBy`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.DragBy) | Press, move in steps ([`telatest.Steps`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Steps)) and release: a real drag |
| [`App.ClickAt`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ClickAt)(x, y), [`App.DragFromTo`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.DragFromTo)(from, to) | The same without locators, at window coordinates in logical pixels: for a canvas, a chart or a slider track (find the box with `App.Bounds`); `ClickAt` takes the same options as `Click`, so `app.ClickAt(x, y, telatest.Right())` opens a context menu at a point |
| [`App.MouseMove`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.MouseMove), [`App.MouseDown`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.MouseDown), [`App.MouseUp`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.MouseUp) | The pointer by hand. `MouseDown(tela.MouseButtonRight)` holds another button |
| [`App.MouseMoveBy`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.MouseMoveBy)(dx, dy), [`App.RefusePointerLock`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.RefusePointerLock)(refuse) | The motion of a mouse that an element has [locked](Events#games-and-cameras), or the pointer moved by a distance without a lock; and a system that refuses the lock. `app.Press("Escape")` releases it, as the user does |
| [`App.Press`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Press) | A key or combination, Playwright's syntax: `"Enter"`, `"Shift+Tab"`, `"Control+s"`, `"ArrowDown"`, `"a"` |
| [`App.KeyDown`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.KeyDown), [`App.KeyUp`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.KeyUp) | Hold what `Press` presses, and let it go: `app.KeyDown("w")`, `app.Advance(time.Second)`, `app.KeyUp("w")` for a [game or a camera](Events#games-and-cameras). `app.KeyDown("Shift")` counts for the clicks, moves and keys until its `KeyUp` |
| [`App.ConnectGamepad`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ConnectGamepad)(name) | A gamepad in the user's hands: `Down`, `Up` and `Press` of a button by its place, `LeftStick(x, y)`, `RightStick(x, y)`, `Triggers(left, right)`, `Rumbling()` and `Disconnect()`. The app has no other: a test opens none of the computer's |
| [`App.Type`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Type) | Characters one key at a time (an upper case letter has no Shift, like Playwright's `keyboard.type`) |
| [`App.Fill`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Fill) | Replaces a text field's value like Playwright's `fill`, firing `OnBeforeInput` and `OnChange` once |

**Auto-wait.** Before acting, an action waits until the element is visible,
enabled, in view (it scrolls it into view) and not covered by another element.
Before and after, the app is *settled*: pending state updates are applied and
frames run until nothing is dirty and no animation or scroll fling is running.
Infinite animations (`animate-spin`) are not waited for. Neither is an app that never
goes quiet otherwise (a goroutine that sets state all the time): it is logged once and
actions then run only a few frames. This is decided in app time, so a slow machine never cuts a finite
animation short.

## Expectations

Expectations retry, letting a frame of app time and a moment of real time pass
between tries, until they hold or the timeout expires. State set by a goroutine
arrives.

| Expectation | Passes when |
|---|---|
| [`App.ExpectText`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectText), [`App.ExpectNoText`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectNoText) | The window's text content contains (or no longer contains) the text |
| [`App.ExpectRole`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectRole)(role, name) | An element with that role and name is visible |
| [`App.ExpectCount`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectCount)(l, n) | The locator matches exactly `n` elements |
| [`App.ExpectFocused`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectFocused) | The located element has the keyboard focus |
| [`App.ExpectValue`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectValue) | The located text field holds the value |
| [`App.Expect`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Expect)(l, states...) | The located element has all the states: [`telatest.Checked`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Checked), `Pressed`, `Selected`, `Expanded`, `Disabled`, `Focused`, `Invalid` (each takes a `bool`), [`telatest.Sort`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Sort)(order), [`telatest.Current`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Current)(token), [`telatest.HasName`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#HasName) and [`telatest.HasValue`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#HasValue); the widget properties the aria snapshot does not print, [`telatest.HasRange`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#HasRange)(now, min, max), [`telatest.HasPopup`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#HasPopup)(kind), [`telatest.ActiveDescendant`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#ActiveDescendant)(loc) (or [`NoActiveDescendant`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#NoActiveDescendant)()) and [`telatest.Controls`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Controls)(loc), where `loc` locates the one element the reference must point to. The failure shows the element's actual states and its aria line |
| [`App.ExpectAria`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectAria) | The aria snapshot equals the YAML (dedented, so a raw string may be indented) |
| [`App.WaitFor`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.WaitFor)(what, cond) | `cond()` reports true: for conditions locators cannot see |
| [`App.ExpectIdle`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectIdle) | Nothing asks for a frame or waits for a deadline: a forgotten `UseInterval`, an endless animation or a toast's timer fail it, naming what is pending |

Inspection helpers that do not wait: [`App.Count`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Count), [`App.Bounds`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Bounds)
(a `tela.Rect` in window coordinates, like `ElementRef.Bounds`),
[`App.PixelAt`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.PixelAt)(x, y) (the color of the frame at a logical point; at scale 2 it reads the device pixel `(2x, 2y)`),
[`App.AriaSnapshot`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.AriaSnapshot), [`App.LayoutJSON`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.LayoutJSON) (the layout tree of `tela inspect --layout`, for the app as it is now), [`App.LayoutJSONOf`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.LayoutJSONOf) (the subtree of one element), [`App.Screenshot`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Screenshot), [`App.Cursor`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Cursor) (the
CSS name of the mouse cursor) and [`App.Stats`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Stats) (counters of builds,
skipped builds and layout and paint passes, to assert how narrow an update was).
[`App.Measure`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Measure)(f) runs `f`, settles, and returns the difference of the counters:
`st := app.Measure(func() { app.Click(inc) })`, then `st.Builds`.
[`App.Resize`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Resize)(w, h) and [`App.SetScale`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.SetScale)(s) change the window's
logical size or display scale and keep the state, as a user resizing the window or moving it to
another monitor: breakpoint variants and layout follow.

```go
func TestSignup(t *testing.T) {
	app := telatest.Mount(t, Signup(), telatest.Size(400, 300))

	email := telatest.ByRole("textbox", "Email")
	app.Fill(email, "ana@example.com")
	app.ExpectValue(email, "ana@example.com")

	app.Press("Enter") // implicit submission
	app.ExpectText("Welcome, ana@example.com")
}
```

```go
func Signup() tela.Node { return tela.C(signup) }

func signup() tela.Node {
	email, setEmail := tela.UseState("")
	welcome, setWelcome := tela.UseState("")
	return Form(OnSubmit(func(tela.SubmitEvent) { setWelcome.Set("Welcome, " + email) }),
		Label(For("email"), Text("Email")),
		Input(ID("email"), Bind(email, setEmail)),
		P(Text(welcome)),
	)
}
```

## Checking accessibility

[`App.ExpectAccessible`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectAccessible) runs rules after axe-core's on the screen as it is now, and fails the test listing each violation with its rule, the element's line of the aria snapshot, its source when the app is mounted with [`telatest.Instrument()`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Instrument), and the fix. Call it in each state worth checking, with an overlay open or a form showing its errors:

```go
app := telatest.Mount(t, Settings(), telatest.Instrument())
app.ExpectAccessible()
app.Click(telatest.ByRole("button", "Delete account"))
app.ExpectAccessible(telatest.DisableRules("target-size"))
// telatest: ExpectAccessible: 1 accessibility violation:
//
// 1. aria-command-name (critical): a button needs an accessible name
//     element: button [src=settings.go:42]
//     fix: give it text content, h.AriaLabel("...") or h.AriaLabelledBy(...)
```

The rules have axe's IDs (`aria-command-name`, `aria-input-field-name`, `aria-toggle-field-name`, `aria-dialog-name`, `aria-required-attr`, `aria-valid-attr-value`, `focus-order-semantics`, `target-size`...); [`telatest.Rules()`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Rules) lists them with their impact and tags. Options follow `@axe-core/playwright`: `WithRules(ids...)` and `WithTags("wcag2aa")` run only those, `DisableRules(ids...)` accepts one rule's violations for one call, and `Exclude(locator)` leaves out a subtree. [`App.Audit`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Audit) returns the `[]Violation` instead of failing. `target-size` is WCAG 2.2's 2.5.8: 24x24 CSS pixels, or a 24 px circle with no other target in it; inline links and disabled controls are exempt.

Six more rules look at what is on screen rather than at the tree: `color-contrast` (WCAG 1.4.3, on the colors the frame composites) and `click-events-have-key-events` run by default; `text-clipped`, `text-overlap`, `target-overlap` and `focus-visible` (Tab through the screen and compare frames) run when you name them, with `WithRules` or, for the first three, `WithTags("layout")`, since a layout check judges one window size and the last one moves the focus. Each is a heuristic that skips what it cannot judge (text over an image or gradient, truncation on purpose, overlays, text fields' caret); [`tela check` and `tela verify`](CLI#tela-check-and-tela-verify) run them all over a package's screens in light and dark, at several widths, with large text, right-to-left and in another language.

## The clock

The window's clock is **manual**. It starts at zero and moves only when the app
waits or the test calls [`App.Advance`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Advance), so animations, scroll flings and
timers are deterministic. Frames are paced like a 60 Hz display. A long-press
timer, or the fade of an overlay scrollbar, fires only when the clock reaches
it:

```go
func TestLongPress(t *testing.T) {
	app := telatest.Mount(t, LongPress())

	app.Hover(telatest.ByRole("button", ""))
	app.MouseDown()
	app.Advance(600 * time.Millisecond) // the arena recognizes a long press at 500 ms
	app.MouseUp()

	app.ExpectText("Held")
}
```

```go
func LongPress() tela.Node { return tela.C(longPress) }

func longPress() tela.Node {
	held, setHeld := tela.UseState(false)
	return Button(OnLongPress(func(tela.PointerEvent) { setHeld.Set(true) }),
		IfElse(held, Text("Held"), Text("Press and hold")))
}
```

For a touch long press there is no need to hold by hand:
`app.LongPress(telatest.ByRole("button", "Press and hold"))` presses a finger,
moves the clock past the threshold and lifts it.

[`App.Now`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Now) returns the clock.

### Capturing an animation

Actions settle the app, so a screenshot after `Click` shows the end of the
transitions it started. To look at the frames in between, mount with
[`telatest.NoSettle`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#NoSettle): the events of an action, `Screenshot` and `Golden`,
and the queries `AriaSnapshot`, `Count`, `Bounds`, `Stats` and `Cursor`,
then handle only the work due (state updates and the frames they ask for)
and leave running transitions and animations where they are; the clock moves
with `Advance`.

```go
func TestDialogEntrance(t *testing.T) {
	app := telatest.Mount(t, Dialog(), telatest.NoSettle())
	app.Click(telatest.ByRole("button", "Open"))
	app.Advance(100 * time.Millisecond)
	app.Golden("dialog_100ms.png") // 100 ms into the entrance
}
```

[`App.Film`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Film)(span, every, act) captures the whole motion that `act`
starts, a frame every `every` of the app's time, without `NoSettle`.

Actions still wait for their target and settle the app before acting, so the
animations an earlier step started end before the next action. Expectations
keep polling, but their first try handles only the work due and the clock moves
only between failed tries, a frame at a time. See [Animation](Animation) for
what animates.

### Data that loads (`UseAsync`)

Settling also waits, in real time, for the `tela.UseAsync` runs in flight, so a
query, an action or a snapshot never captures the loading state. A run that has
not returned within the `Timeout` fails the test, naming it (its component and
where `UseAsync` is called). To look at the loading state (a skeleton, a
spinner) or to act while it loads, mount with `telatest.NoSettle()`: nothing
waits for the runs then, `app.Pending()` names them, and an expectation finds
the result once a run ends. `telatest.Render`, `AriaSnapshot` and `LayoutJSON`
(so `tela snapshot` and `tela inspect`) wait up to the `Timeout` too, then
capture the loading state with a warning naming the run.

Each item of `app.Pending()` has a `Kind` (`telatest.PendingTimer`,
`PendingAsync`, `PendingCaret`...), so a test or a tool checks what keeps the
app awake without matching text. A `tela.UseGo` goroutine that has not
returned is pending too (`PendingGo`): nothing waits for it, as it may live as
long as its component, and `ExpectIdle` does not count it.

### Canvases and textures

A [canvas](Canvas) that asks for frames with `RequestFrame` moves with `Advance`. For a
[texture](Hooks#external-textures-usetexture) the test plays what renders it:
`app.TextureSize(loc)` is the size to render at, and `app.SubmitTexture(loc, img)` (or
`SubmitTextureYUV`) shows a frame. When the app has a goroutine that loops on
`NextFrame`, `app.StepTexture(loc)` runs one frame and waits until that goroutine has
rendered it, so a golden does not depend on timing. `telatest.WithTextureDevice` plays
the GPU that imports the app's buffers.

## Goldens

[`App.Golden`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.Golden) compares the window's pixels with `testdata/<name>` next
to the test, **bit by bit**: Tela renders the same pixels on every platform and
architecture, so only a deliberate change should alter a golden. Regenerate
them and review the PNG before committing:

```bash
TELA_UPDATE=1 CGO_ENABLED=0 go test ./...
```

On a mismatch, `<name>_actual.png` and `<name>_diff.png` are written next to
the golden. Opt in to fuzziness with [`telatest.Tolerance`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Tolerance)(maxDelta, maxPixels).
The picture is in physical pixels, so it depends on `Size` and `Scale`, and it
shows overlay scrollbars while they are visible: advance the clock to hide them
when that matters.

[`App.GoldenScales`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.GoldenScales)(name, 1, 2) compares one golden per display scale,
`testdata/<name>_x1.png`, `<name>_x2.png`, re-rendering the app at each scale
and keeping its state.

[`App.AriaGolden`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.AriaGolden) does the same for the aria snapshot, in a text file;
use it for snapshots too long to write in the test. For short ones prefer
`ExpectAria`.

## Without a test

[`telatest.Render`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#Render), [`telatest.AriaSnapshot`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#AriaSnapshot) and [`telatest.LayoutJSON`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#LayoutJSON) mount a tree,
run frames until it is quiet, and return the image, the aria snapshot or the
layout JSON. They need no `*testing.T`; `tela snapshot` and `tela inspect` are
built on them, and so can your own tools be.

```go
func Thumbnail() (*image.RGBA, error) {
	return telatest.Render(Counter(), telatest.Size(400, 300), telatest.Scale(2))
}
```

## Testing the app as it runs

[`telatest.MountApp`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#MountApp)(t, App) mounts `App.Root` in a window configured like
the app: its size, `RootClass`, `ColorScheme`, `Theme`, `ClassAliases`, `Fonts`,
`Hyphenation`, scrollbar and scroll settings and `Dev`. It is the same `App` that
`tela.Main(App)` runs and that `tela snapshot` reads from the package, so the
test, the PNG and the window agree; options after it override the app:

```go
var App = tela.App{Title: "Notes", Width: 900, Height: 600, RootClass: "bg-background", Root: Notes()}

func TestNotes(t *testing.T) {
	app := telatest.MountApp(t, App)
	app.ExpectText("Notes")
}
```

[`telatest.FromApp`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#FromApp)(App) is the same as an option, for a test that mounts
something else (a struct component, a [`tela.Preview`](https://pkg.go.dev/github.com/kuronosu/tela#Preview)) in the app's window:
`telatest.Mount(t, Previews["mocked"], telatest.FromApp(App))`.

`MountApp` also applies the fields of the OS window: `Title`, `AppID`, the size
limits, `FixedSize`, `Frameless`, `TitleBarOverlay`, `Transparent`, `AlwaysOnTop`, `Hidden`,
`Icon`, `TitleBar`, `Backdrop`, `Placement`, `OnClose` and `OnQuit` (`FromApp` applies only
`Transparent`, so tools that only render the screen see it visible). The options `telatest.Title`, `AppID`,
`MinSize`, `MaxSize`, `FixedSize`, `Frameless`, `TitleBarOverlay`, `Transparent`,
`AlwaysOnTop`, `StartHidden`, `Icon`, `TitleBar`, `Backdrop`, `Placement`, `OnClose`, `OnQuit` and `Screen` (the size of the fake screen that maximized windows fill) set them by
hand for `Mount`.

A tool that drives the app from another program (Appium, FlaUI, XCUITest, dogtail)
finds an element by its role and name, as `ByRole` does, or by its
[`h.ID`](https://pkg.go.dev/github.com/kuronosu/tela/h#ID): it is the AutomationId on Windows, the
AXIdentifier on macOS, and on Linux the AccessibleId and the attribute `id` of AT-SPI. One
made with `tela.UseID` is not there, since another run may give another. An element
without a role, a name or a focus is not in those trees, with an ID or not.

## Several windows

An app has one window per mounted `tela.Window`, besides its main window. The
headless backend plays a fake window manager: it grants every request at once,
gives hidden and minimized windows no frames, and records parents, modality,
hit regions and caption presses. `Mount` returns the `*telatest.App` of the
main window; `app.Windows()`, `app.Window(title)`, `app.WindowAt(i)`,
`app.LastWindow()` and `app.WaitForWindow(f)` (Playwright's
`waitForEvent('popup')`) return one scoped to another window, with the same
queries, actions, expectations, goldens and pixels, and always the same value
for a window. Selecting waits for the window to open; a click or a key in a
window that is not the active one activates it first.

```go
func TestSettingsWindow(t *testing.T) {
	app := telatest.MountApp(t, App)
	settings := app.WaitForWindow(func() {
		app.Click(telatest.ByRole("button", "Settings"))
	})
	settings.ExpectText("Preferences")
	settings.Golden("settings.png")
	if !app.Blocked() { // Settings is Modal: the main window takes no input
		t.Error("the main window is not blocked")
	}

	settings.RequestClose() // the close button; the window's OnClose decides
	settings.ExpectClosed()
	app.ExpectWindowCount(1)
}
```

What the user does with the window manager: `RequestClose`, `Minimize`,
`Maximize`, `Unmaximize`, `SetFullscreen`, `Restore`, `MoveWindow`, `Resize` and
`BringToFront`. The window itself: `Title`, `WindowState`, `WindowSize`,
`Placement`, `Modal`, `Parent`, `Blocks` and `BlockedBy`, with the
expectations `ExpectTitle`, `ExpectWindowState(telatest.Maximized(true),
telatest.Active(false))`, `ExpectClosed`, `ExpectWindowCount` and
`ExpectNoWindow`.

`telatest.NoServerDecorations()` plays a desktop whose compositor draws no title
bars (GNOME on Wayland): every window reports `ClientSideDecorations`, and a
framed window without a `h.WindowDrag` area of its own gets Tela's fallback
title bar, with its buttons (`ByRole("button", "Close")`) and the content below
it.

For a custom title bar (`h.WindowDrag`, `h.WindowControl`), `HitRegions` and
`HitAt` read what the window sent to the OS; a click on the drag area is the
OS's press (`CaptionDrags`, and a double click maximizes), and the control
buttons act on click:

```go
app.ClickAt(20, 18)                 // a press on the drag area starts a move
app.DoubleClick(telatest.ByTestID("titlebar"))
app.ExpectWindowState(telatest.Maximized(true))
app.Click(telatest.ByRole("button", "Close"))
app.ExpectQuit()
```

`ExpectQuit` waits for `tela.Quit`, or for the main window to be closed when
the app has no `OnClose`. The app is then over, as when `tela.Main` returns:
every window is unmounted, the cleanups of the effects have run, and using the
app fails the test; `HasQuit` and `ExpectRunning` check that it quit or did not
(an `OnClose` that hides the window keeps it running).

## Desktop services

The headless backend is also a fake desktop for package `desktop` (see
[Windows and Desktop](Windows-and-Desktop)). It shows nothing: it records the
file dialogs, message boxes, notifications and tray icons the app asks for, and
the test answers and clicks them as the user would. **Nothing answers by
itself**: a dialog stays open until the test answers it, and the callback of the
app runs then, on the UI thread, as in a real run.

```go
func TestOpenAndClose(t *testing.T) {
	telatest.TempDesktopDirs(t) // settings and window placements go to a temporary folder
	app := telatest.MountApp(t, App)

	app.Click(telatest.ByRole("button", "Open…"))
	app.AnswerFileDialog("/home/ana/ideas.md") // no paths: the user cancels
	app.ExpectText("ideas.md")

	app.Click(telatest.ByRole("button", "Close"))
	app.AnswerMessage(desktop.AnswerYes) // "Save the changes?" — Yes
	app.ExpectWindowState(telatest.Hidden(true))

	app.ClickTrayItem("Show Notes") // a submenu: ClickTrayItem("Theme", "Dark")
	app.ExpectWindowState(telatest.Hidden(false))
}
```

| Call | Does |
|---|---|
| `telatest.TempDesktopDirs(t)` | Points `ConfigDir`, `DataDir`, the settings store and saved window placements at a new temporary directory for the test (through `TELA_DESKTOP_DIR`), and flushes the stores before it is removed. Call it before the app reads a setting; like `t.Setenv`, not in parallel tests |
| `app.FileDialogs()` | The open dialogs: `Kind`, `Title`, `Directory`, `DefaultName`, `Filters` |
| `app.AnswerFileDialog(paths...)` | Answers the oldest one; no paths cancels. Fails when none is open |
| `app.MessageBoxes()` | The open message boxes: `Kind`, `Title`, `Text`, `Buttons`, and `Drawn` |
| `app.AnswerMessage(desktop.AnswerNo)` | Answers the oldest one. A box drawn by Tela gets a real click on its button; fails when the box has no such button |
| `app.Notifications()` | Every notification shown, oldest first, closed ones included: `Title`, `Body`, `Actions` (labels), `Closed` |
| `app.ClickNotification(title)`, `ClickNotificationAction(title, label)`, `DismissNotification(title)` | The user clicks it, one of its buttons, or closes it (its `OnClose` runs). A click without an `OnClick` gives the `Open` link to `desktop.UseLaunch` |
| `app.Tray()`, `app.Trays()` | The icon: `Tooltip`, `Menu` (`TrayItem`s) and how many times it changed |
| `app.ClickTray()`, `app.ClickTrayItem(path...)` | A click on the icon; a choice in its menu, named by label (labels of the submenus first). Fail unless the app shows exactly one icon |
| `app.PrintDialogs()` | The open print dialogs (`desktop.Print`): `Title`, `Pages`, `PageSize`, `Paper`, `Landscape` and the `PDF` |
| `app.AnswerPrintDialog(desktop.PrintResult{Printed: true})` | Prints, with the dialog's paper or the one given; a zero result cancels |
| `app.PrintDialogPage(i, dpi)` | Page `i` of the job drawn at `dpi`, as Windows prints it |
| `app.Document(opts)`, `app.PDF(opts)`, `app.Pages(opts)`, `app.GoldenPages(name, opts)` | The app's root laid out on pages (`tela.Paginate`) with the app's fonts and theme: the document, its PDF, its pages at 96 dpi, and the pages against `testdata/<name>_p1.png`… |
| `app.Unsupported(telatest.FileDialogs, ...)` | From now on the desktop lacks those services (`FileDialogs`, `MessageBoxes`, `Notifications`, `TrayIcons`, `OpenURLs`, `Printing`, `Sharing`...; the [`DesktopService`](API-Reference-telatest#type-desktopservice) constants are all of them): the calls return errors wrapping `desktop.ErrUnsupported`, and a message box is drawn. Without arguments, everything is supported again |

`Unsupported` is how you test the fallbacks: `app.Unsupported(telatest.FileDialogs)`
and the app must show its path field instead.

## Drag and drop

The headless backend plays the OS for drag and drop
([Desktop Integration](Desktop-Integration#drag-and-drop)): it drags files from a
"file manager", moves drags between windows and ends them in "another
application", and the app's `OnDragEnter`, `OnDragOver`, `OnDragLeave`, `OnDrop`
and the source's `OnDragEnd` run as for a user. **Nothing is faked in the app's
code**: a target that does not call `PreventDefault` gets no drop.

```go
func TestDropFiles(t *testing.T) {
	var dropped []string
	app := telatest.Mount(t, DropZone{OnFiles: func(f []string) { dropped = f }})
	path := filepath.Join(t.TempDir(), "ideas.md") // absolute; the file need not exist

	app.HoverDrag(telatest.ByTestID("drop"), telatest.Carrying(telatest.DragFiles(path)))
	app.ExpectText("Release to add them") // the drag-over state
	app.LeaveDrag()
	app.ExpectText("Drop files here")
	app.CancelDrag() // the drag was still going: end it before starting another

	if app.DropFiles(telatest.ByTestID("drop"), path) == tela.DropNone {
		t.Fatal("the drop was refused")
	}
	if len(dropped) != 1 || dropped[0] != path {
		t.Errorf("dropped %v", dropped)
	}
}
```

| Call | Does |
|---|---|
| `app.DropFiles(loc, paths...)` | Another application drops files on the element. Returns the `tela.DropEffect` the app accepted: `tela.DropNone` when it refused |
| `app.DropData(loc, payload)` | The same for a payload built with `telatest.DragFiles`, `DragText`, `DragHTML`, `DragPNG(img)` or `DragType(mime, s)`; combine representations, best first, with `payload.And(other)` |
| `app.HoverDrag(loc, opts...)` | Moves a drag over the element and leaves it there, so you can check the drag-over state. With `telatest.Carrying(payload)` it starts another application's drag first; `telatest.Allowed(tela.DropCopy)` narrows its effects |
| `app.DropOn(loc, opts...)` | Releases the drag over the element (after moving it there) and returns the effect |
| `app.LeaveDrag()`, `app.CancelDrag()` | The drag leaves the window (`OnDragLeave`); the user presses Escape (`OnDragEnd` gets `DropNone`) |
| `app.StartDrag(from)` | Presses on a `Draggable` element and moves until the app starts a drag. The element must put data in its `OnDragStart`, or the test fails |
| `app.DragTo(from, to)` | `StartDrag`, `HoverDrag` and `DropOn` in one, like Playwright's `dragTo`. `app.DragToWindow(from, otherWindow, to)` ends in another window of the app |
| `app.DropOutside(effect)` | Ends a drag the app started over another application, which performs `effect` (`tela.DropMove` makes the source's `OnDragEnd` delete its copy) |

`app.Drag`, `DragBy` and `DragFromTo` are the pointer drag *gesture* (`OnDrag`,
sliders, movable panels); they are not drag and drop.

## Desktop integration in tests

The services of [Desktop Integration](Desktop-Integration) are fakes in the headless
desktop, and the test plays the part of the OS or the user. As with the other
[desktop services](#desktop-services), call `telatest.TempDesktopDirs(t)` first.

| Feature | Calls |
|---|---|
| Global shortcuts | `app.GlobalShortcuts()` lists what is registered (`ID`, `Keys`, `Status`, `Trigger`). `app.PressShortcut(id)` and `ReleaseShortcut(id)` are the user pressing it (the test fails if it is not bound). `app.SetShortcutStatus(id, desktop.ShortcutTaken, "")` plays the OS: taken, refused, revoked, or bound to other keys (`desktop.ShortcutBound` with a trigger). `app.SetShortcutUnassigned(id)` is Hyprland, bound with no keys (an empty `Trigger`); `app.FailShortcuts(desktop.ErrAppNotRegistered)` makes later registrations fail as on a Linux desktop without the app's entry |
| Launches | `app.InjectLaunch(desktop.Launch{Args: ...})` is a second start that forwards its arguments: the window comes forward and `UseLaunch` runs. `Source: desktop.LaunchOpened` is a link or a file from the OS, and `Source: desktop.LaunchNotification` a click on a notification that an earlier process left, with its link in `Args`; `AtStart: true` says it started the app. `SingleInstance` claims nothing in tests. `telatest.StartLaunch(desktop.Launch{Args: ..., AtLogin: true})` is the app's own start: `UseLaunch` gets it once (Source `LaunchStart`, `AtStart`, and `AtLogin` for a start at login). `app.AskForFileDefaults(true)` plays Windows: `desktop.MakeDefault` of a file type returns `DefaultAsked` (see `app.DefaultsAsked()`) until `app.SetDefaultHandler` plays the user's choice |
| Clipboard | `app.Clipboard()` returns a `*tela.DataTransfer` with what the app copied. `app.SetClipboard(&dt)` is another application copying (nil empties it); then `app.Press("ControlOrMeta+V")`. `app.PrimarySelection()` is the text of Linux's primary selection |
| Secrets | `app.StoredSecret(name)` and `app.SetStoredSecret(name, b)` read and seed the keyring; `app.FailSecrets(desktop.ErrSecretCanceled)` makes every secret call fail (nil stops it); `app.Unsupported(telatest.Secrets)` is a desktop without a keyring |
| Location | A request waits until the test answers, as for a user who reads the question. `app.SetLocation(desktop.Location{Latitude: 4.711, Longitude: -74.0721, Accuracy: 20})` allows it and puts the device there; again, it moves. `app.FailLocation(desktop.ErrLocationDenied)` is the user saying no (nil: waiting again). `app.LocationRequests()` lists the accuracy of what goes on: empty before the user acts and after the component is gone. `app.Unsupported(telatest.Location)` is a system without it |
| Cameras | `app.Camera()` shows them a picture, refuses the permission and unplugs them ([Camera](Camera#testing)) |
| Trash | `desktop.MoveToTrash` moves the file into a temporary folder of the test, so it leaves its place; `app.Trashed()` lists the paths. `app.FailTrash(err)` makes every call fail (nil stops it); `app.Unsupported(telatest.Trash)` is a desktop without a trash, where the file stays |
| Links and file types | `app.Registrations()` lists what the app registered (`Association` as `"notes:"` or `".note"`, the `App` and `Default`). `app.HoldAssociation(desktop.URLScheme("notes"), "Other App")` makes another application own it, so `Register` fails with `ErrAssociationTaken`; `app.SetDefaultHandler(assoc, "Other App")` sets the default. `app.RegisteredApps()` lists what `desktop.RegisterApp` registered, and `app.HoldAppEntry(id, path)` plays a package's desktop entry of the app |
| Native menus | `telatest.PreferNativeMenus()` is `App.NativeMenus`. `app.PopupMenus()` lists the open native context menus; `app.ChoosePopupItem("Delete")` (labels from the submenus down) and `app.DismissPopupMenu()` answer one. `app.MenuBar()` reads a native menu bar and `app.ChooseMenuItem("File", "New")` chooses in it. `app.AppMenuBar()` and `app.AppMenuItems()` read the app's bar (`desktop.AppMenuBar`) and macOS's app menu items, and `app.ChooseAppMenuItem("File", "New Note")` chooses in them; role items are reported like any item, so the app performs them |
| Sound | The app has a speaker and a microphone of its own, on its clock, and nothing is heard outside (see [Audio](Audio)). `app.Audio().Sounds()` lists what it played, a `Sound` for each stream (`Name`, `Device`, `Format`, `Playing`, `Samples`, with `Duration()` and `Peak()`), and `app.Advance(d)` makes the time pass. `app.Audio().Speak(samples)` is the microphone hearing them, `DenyMicrophone(true)` is the system refusing it (`audio.ErrPermission`) |
| Audio devices | `app.Audio().Devices()` lists them; `AddDevice(telatest.AudioDevice{ID: "usb", Name: "USB headset", Default: true})`, `RemoveDevice(id)` and `SetDefaultDevice(id)` are the user plugging, unplugging and choosing in the system's settings. `telatest.WithAudioDevices(...)` mounts the app in a computer with those devices, or with none |
| Media session | `app.MediaSession()` is what the system's media controls show (`Title`, `Artist`, `Album`, `Artwork`, `State`, `Position`, `Duration`, `Actions`, `Volume`, `Shuffle`, `Repeat`, and `Updates`, how many times it changed), nil when there is none. `app.SendMediaAction("toggle")` is a media key (`play`, `pause`, `toggle`, `stop`, `nexttrack`, `previoustrack`, `seekforward`, `seekbackward`, `raise`), `app.SeekMedia(d)` a drag in the controls' bar, `app.SetMediaVolume(v)` their volume, and `app.SetMediaShuffle(true)` and `app.SetMediaRepeat("one")` (`off`, `one`, `all`) their modes; each fails the test when the app does not offer it. `app.Unsupported(telatest.MediaSessions)` is a desktop without sessions |
| Share sheet | `app.ShareSheets()` lists what the open ones have (`desktop.ShareData`); `app.AnswerShare(true)` is the user sharing it, and `false` canceling. `app.Unsupported(telatest.Sharing)` is a system without one |
| The screen kept on | `app.KeepsAwake()` says whether the app asks for it (`desktop.UseKeepAwake`, a video that plays). `app.Unsupported(telatest.WakeLocks)` is a system that cannot |
| The network | `app.SetOnline(false)` takes it away and `true` brings it back (`desktop.UseOnline`, the queries of package `web`) |
| The icon's number | `app.Badge()` is what `desktop.SetBadge` set, 0 for none. `app.Unsupported(telatest.Badges)` is a system without them |
| Unsupported | `app.Unsupported(telatest.GlobalShortcuts, telatest.Secrets, telatest.NativeMenus, telatest.ClipboardData, telatest.Associations, telatest.Trash, telatest.AppMenu, telatest.MediaSessions)`: from now on the calls return `desktop.ErrUnsupported`, and kit draws its menus. `telatest.WithUnsupported(...)` is the same as a mount option, for what a component asks when it mounts (`AppMenu` alone plays Windows, where the app's bar goes to every window; with `NativeMenus` too, Linux). Test the fallbacks |
| Opened links and startup | `app.OpenedURLs()` lists the URLs the app opened (`tela.OpenURL`, a link, `oauth`'s sign-in). `app.Tasks()` and `app.RunTask(title)` are the jump list or Dock menu, `app.RecentDocuments()` the recent files, `app.StartsAtLogin()` and `app.SetStartsAtLogin(on)` the start at login |
| Unsaved changes | `app.UnsavedChanges()` reports whether a window says it has unsaved work (`tela.UseUnsavedChanges`) |
| Quit and title bar | `app.RequestQuit()` plays Cmd+Q (`App.OnQuit`, or a close request for every window). `telatest.TitleBarOverlay()`, `OnQuit(f)` and `TitleBarControls(rect)` are the options of the same `tela.App` fields (`MountApp` applies them), `PlatformKeys("darwin")` gives an overlay window the Mac's traffic lights, and `app.SetTitleBarControls(rect)` moves them. The headless desktop has the app menu bar by default; kit draws its app `Menubar` unless `PreferNativeMenus()` |

```go
func TestVaultAndLinks(t *testing.T) {
	telatest.TempDesktopDirs(t)
	app := telatest.Mount(t, Vault{})

	app.FailSecrets(desktop.ErrSecretCanceled) // the user dismissed the unlock prompt
	app.Click(telatest.ByRole("button", "Unlock"))
	app.ExpectText("the keyring stayed locked")

	app.FailSecrets(nil)
	app.SetStoredSecret("library-key", []byte("k"))
	app.Click(telatest.ByRole("button", "Unlock"))
	app.ExpectText("unlocked")

	app.HoldAssociation(desktop.URLScheme("notes"), "Other App")
	if _, err := RegisterLinks(false); err == nil {
		t.Fatal("registered over another application")
	}
}
```

### System settings

The options set what the system says when the app mounts:
`telatest.Dark()`, `ReducedMotion()`, `HighContrast()`, `CoarsePointer()`, `TextScale(1.25)` and
`AccentColor(c)`. The methods change it while the app runs, as the user does in the
system's settings: the tree restyles and the components that read the setting
rebuild.

```go
func TestReadout(t *testing.T) {
	app := telatest.Mount(t, Readout{}, telatest.TextScale(1.5), telatest.HighContrast())
	app.ExpectText("Text scale 1.50")

	app.SetTextScale(2) // also SetDarkMode, SetReducedMotion, SetHighContrast, SetCoarsePointer, SetAccessKeyCues, SetAccentColor
	app.ExpectText("Text scale 2.00")
	app.Golden("readout_big.png") // rem values doubled; px values did not move
}
```

A test that checks the `contrast-more:` classes mounts with `telatest.HighContrast()`,
one of the `pointer-coarse:` classes with `telatest.CoarsePointer()`,
and compares a golden or reads the layout (`app.Bounds`). The scale is 1 by
default, so goldens do not depend on the machine that renders them.

### Fonts

Tests never use the system's fonts: text is drawn with the fonts of
`tela.App.Fonts` (with `telatest.FromApp(App)`, or `telatest.Fonts(...)` for a
test of its own) and then Tela's standard fonts (Inter, JetBrains Mono,
Source Serif 4, Noto Color Emoji, Noto Sans Arabic), so goldens are the same on
every machine. A font that cannot be used (a `FontFS` pattern that matches no
file, a file that is not a font) fails the test at `Mount`. See
[Fonts](Fonts).

### Platform keys

Shortcuts differ per platform: Command on a Mac, Control elsewhere. Press
them with `ControlOrMeta`, which follows the app's platform like
`e.CmdOrCtrl()` does, and test another platform's conventions on any OS with
`telatest.PlatformKeys(goos)` (a `runtime.GOOS` value). It sets the text
fields' bindings too (Command+A, Option+Left by word on a Mac), for this app
only, so parallel tests with different platforms do not interfere.

```go
func TestSaveShortcut(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		app := telatest.Mount(t, Editor{}, telatest.PlatformKeys(goos))
		app.Press("ControlOrMeta+s") // Meta+s under "darwin", Control+s otherwise
		app.ExpectText("Saved")
	}
}
```

## Testing a package of screens

Write one test per behavior. The apps in the repository's
[`examples/`](https://github.com/kuronosu/tela/tree/main/examples) have complete
suites to copy from: goldens at scale 1 (and 2 for a few scenes), aria snapshots
and interaction tests.
