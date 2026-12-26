# Accessibility

Every element has a place in a **semantics tree**: a role, an accessible name,
a description, states and a value, computed the way browsers do (HTML-AAM and
AccName 1.2, checked against Playwright). Screen readers read this tree, tests
query it with `ByRole`, `tela inspect` prints it, and an agent reads it to
understand a screen.

## Screen readers

There is nothing to turn on in the app. Tela gives the tree to the system's
accessibility interface, and builds and sends it only when an assistive
technology asks for it (a browser does not say whether one does, so a web app
always sends it):

| Where | Through |
|---|---|
| Linux (Wayland, X11) | AT-SPI2, which Orca reads |
| Windows | UI Automation, which NVDA and Narrator read |
| macOS | NSAccessibility, which VoiceOver reads |
| Browser | an ARIA tree beside the canvas ([Web Apps](Web-Apps)) |

A screen reader can read and operate an app: names, roles, states and values;
text by the lines on screen, soft wraps included, by words and by characters,
with their fonts, colors and language; the labels, description and error message
of a control; live regions, announced without moving the focus; tables and grids
with their headers and spans, also of rows that are not loaded; selecting an item
of a list without opening it, and scrolling the list; setting a slider,
splitter or color area to a number at once; and selecting the
[text outside fields](Forms-and-Text-Input#selecting-static-text), where a user
can. On Linux a paragraph with links is one text, with each link in its place.

The names of some roles that VoiceOver says ("navigation", "tab panel") are
[Tela's own texts](Internationalization#telas-own-texts), in English until a
catalog translates them.

**What has been tried.** Orca and NVDA have been used to read, navigate and
operate a sign-in form. What the bridges give about text lines, styles,
languages, tables, links, selections and settable values came after that and has only been checked by
tests. VoiceOver and Narrator have not been listened to, and no screen reader
has been tried with a browser build. Try your app with the screen readers your
users have.

An element's [`ID`](https://pkg.go.dev/github.com/kuronosu/tela/h#ID) goes there too, for the tests of
[another program](Testing#testing-the-app-as-it-runs); no screen reader says it.

Two limits to know:

- A live region announces its text and the names of its images, but not an
  element that has only an `aria-label`.
- On Linux, announcements need Orca 45 or later, and the keys that jump to the next
  heading, link or table are off until the user presses Orca+Z twice.

## Implicit roles

| Element | Role |
|---|---|
| [`Button`](https://pkg.go.dev/github.com/kuronosu/tela/h#Button) | `button` |
| [`H1`](https://pkg.go.dev/github.com/kuronosu/tela/h#H1) to [`H6`](https://pkg.go.dev/github.com/kuronosu/tela/h#H6) | `heading`, with `[level=N]` |
| [`P`](https://pkg.go.dev/github.com/kuronosu/tela/h#P) | `paragraph` |
| [`Img`](https://pkg.go.dev/github.com/kuronosu/tela/h#Img) | `img` (named by [`Alt`](https://pkg.go.dev/github.com/kuronosu/tela/h#Alt)) |
| [`A`](https://pkg.go.dev/github.com/kuronosu/tela/h#A) with [`Href`](https://pkg.go.dev/github.com/kuronosu/tela/h#Href) | `link` |
| [`Input`](https://pkg.go.dev/github.com/kuronosu/tela/h#Input), [`Textarea`](https://pkg.go.dev/github.com/kuronosu/tela/h#Textarea) | `textbox` (named by its [`Label`](https://pkg.go.dev/github.com/kuronosu/tela/h#Label)); `searchbox` with `Type("search")` |
| [`Strong`](https://pkg.go.dev/github.com/kuronosu/tela/h#Strong), [`Em`](https://pkg.go.dev/github.com/kuronosu/tela/h#Em), [`Code`](https://pkg.go.dev/github.com/kuronosu/tela/h#Code) | `strong`, `emphasis`, `code` |
| [`VirtualList`](https://pkg.go.dev/github.com/kuronosu/tela/h#VirtualList) | `list`, and `listitem` for its items |
| [`Form`](https://pkg.go.dev/github.com/kuronosu/tela/h#Form) with a name | `form` |
| [`Icon`](https://pkg.go.dev/github.com/kuronosu/tela/h#Icon), [`Canvas`](https://pkg.go.dev/github.com/kuronosu/tela/h#Canvas) with a name | `img` (without one an `Icon` is hidden) |
| [`Div`](https://pkg.go.dev/github.com/kuronosu/tela/h#Div), [`Span`](https://pkg.go.dev/github.com/kuronosu/tela/h#Span) | none |

Elements without a role are left out of the snapshot, and their text is merged
into their parent's.

## Roles and ARIA props

For components built from divs, give the role yourself with [`Role`](https://pkg.go.dev/github.com/kuronosu/tela/h#Role)
(WAI-ARIA 1.2). An unknown role panics in dev mode with the closest valid one.
The props follow React's `aria-*` attributes:

| Prop | Sets |
|---|---|
| [`Role`](https://pkg.go.dev/github.com/kuronosu/tela/h#Role) | The role: `"switch"`, `"dialog"`, `"tab"`, `"progressbar"`... |
| [`AriaLabel`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaLabel) | The accessible name, for elements whose content does not name them (an icon button) |
| [`AriaLabelledBy`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaLabelledBy) | Names an element with the text of one or more others (joined by a space), attached with [`Ref`](https://pkg.go.dev/github.com/kuronosu/tela/h#Ref) |
| [`AriaDescription`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaDescription) | A longer hint read after the name |
| [`AriaDescribedBy`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaDescribedBy) | The same, from the text of another element, attached with `Ref` (`AriaDescription` wins over it) |
| [`Lang`](https://pkg.go.dev/github.com/kuronosu/tela/h#Lang) | The language of an element's text, such as `"es"` |
| [`AriaHidden`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaHidden) | Hides the subtree from the semantics tree, not from the screen |
| [`AriaChecked`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaChecked) | Checked state of a checkbox, radio or switch |
| [`AriaPressed`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaPressed) | Makes a button a toggle button and sets whether it is pressed |
| [`AriaSelected`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaSelected) | Selected state of a tab, option, row or cell |
| [`AriaExpanded`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaExpanded) | Whether what a button controls (a menu, a disclosure) is expanded |
| [`AriaDisabled`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaDisabled) | Disabled for assistive technologies without making it inert (`Disabled` does both) |
| [`AriaRequired`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaRequired) | A field the user must fill in |
| [`AriaReadOnly`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaReadOnly) | A widget the user can focus but not edit |
| [`AriaBusy`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaBusy) | An element that is being updated (a list that loads) |
| [`AriaInvalid`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaInvalid) | A field whose value failed validation; it wins over an `Input`'s own validity (an email field with a malformed address is already invalid) |
| [`AriaSort`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaSort) | How a table is sorted by a column header: `"ascending"`, `"descending"`, `"other"` or `"none"` |
| [`AriaCurrent`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaCurrent) | The current item of a set: `"page"` (the link of the page being shown), `"step"`, `"location"`, `"date"`, `"time"` or `"true"`; `"false"` and `""` mean none |
| [`AriaLevel`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaLevel) | Level of a custom heading, list item, row or tree item |
| [`AriaValueNow`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaValueNow), [`AriaValueMin`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaValueMin), [`AriaValueMax`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaValueMax), [`AriaValueText`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaValueText) | The value of a range widget (`slider`, `progressbar`, `spinbutton`, `meter`) |
| [`AriaLive`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaLive), [`AriaAtomic`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaAtomic) | A live region: changes of its content are announced without moving the focus, `"polite"` or `"assertive"` (`"off"` ends one); `Role("status")` and `Role("log")` are polite and `Role("alert")` assertive without it. `AriaAtomic(true)` reads the whole region on a change |
| [`AriaKeyShortcuts`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaKeyShortcuts) | The keys that activate an element, in ARIA's syntax: `"Control+S Meta+S"` (it only describes them; `Ctrl` and `Cmd` panic in dev mode with the right name) |
| [`AriaHasPopup`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaHasPopup), [`AriaControls`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaControls), [`AriaActiveDescendant`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaActiveDescendant), [`AriaModal`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaModal), [`AriaMultiSelectable`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaMultiSelectable), [`AriaOrientation`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaOrientation), [`AriaAutoComplete`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaAutoComplete) | The widget patterns: what a button opens or controls, the active option of a listbox, a modal dialog. [`aria`](Aria)'s hooks set them for you; the snapshot does not print them |
| [`AriaRowCount`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaRowCount), [`AriaRowIndex`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaRowIndex) | The size of a table that has only some of its rows in the tree (a virtualized one) and the position of each |
| [`AriaColCount`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaColCount), [`AriaColIndex`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaColIndex) | The same of the columns; the index goes on the cells |
| [`AriaColSpan`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaColSpan), [`AriaRowSpan`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaRowSpan) | How many columns and rows a cell covers, which `col-span-2` does not tell |
| [`AriaPosInSet`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaPosInSet), [`AriaSetSize`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaSetSize) | The position of an item and the size of its set, for a list, listbox or menu that has only some of its items in the tree; otherwise they are counted (`-1` is an unknown size) |
| [`AriaLabelFn`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaLabelFn) | A name computed from `tela.Value`s when the semantics tree is built: a change of one rebuilds nothing |
| [`AriaValueNowFn`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaValueNowFn), [`AriaValueTextFn`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaValueTextFn) | The value of a range widget computed from `tela.Value`s when the semantics tree is built, as `AriaLabelFn` (`kit.Progress.ValueFn` uses them) |

These props also drive the `aria-*` class variants: `aria-checked:`, `aria-expanded:`,
`aria-pressed:`, `aria-selected:`, `aria-disabled:`, `aria-hidden:`, `aria-busy:`,
`aria-required:`, `aria-readonly:` and `aria-invalid:` (and their `group-` and `peer-` forms) match
when the element's prop is `true`, so the look follows the semantics:
`Button(AriaExpanded(open), Class("aria-expanded:bg-slate-100"))`;
`aria-[sort=ascending]:` and `aria-[sort=descending]:` match the `AriaSort` of a
header (`group-aria-[sort=descending]:rotate-180` turns its arrow), and
`aria-[current=page]:` (also `step`, `location`, `date`, `time` and `true`)
match the `AriaCurrent` of a link or step (Tailwind has no bare `aria-current:`).
A checkbox over several things takes `AriaCheckedMixed()` while only some are
selected: it prints `[checked=mixed]` and matches `aria-[checked=mixed]:`,
not `aria-checked:`.
The aria snapshot prints `[invalid]` (from `AriaInvalid(true)` only, on the
roles that support it) but not `required`, `readonly`, `busy`, the sort, the
current item, live regions, shortcuts or positions in sets, as Playwright's
does not.

```go
func WifiSwitch() tela.Node {
	on, setOn := tela.UseState(true)
	return Button(Role("switch"), AriaChecked(on), AriaLabel("Wi-Fi"),
		Class("h-6 w-11 rounded-full"), IfElse(on, Class("bg-indigo-600"), Class("bg-slate-300")),
		OnClick(func(tela.MouseEvent) { setOn.Set(!on) }),
		Div(Class("size-5 rounded-full bg-white")),
	)
}
```

There are no checkbox, radio, select or slider elements: [`kit`](Kit) has the
components (`kit.Checkbox`, `kit.RadioGroup`, `kit.Select`, `kit.Slider`, `kit.NumberInput`) and
[`aria`](Aria) the hooks behind them. For a control of your own, a `Button` or
`Div` with a `Role`, the state props, `TabIndex` and key handlers is how you
build it.

### A dialog named by its title

```go
func ConfirmDialog(confirm func()) tela.Node {
	title := tela.UseElementRef()
	return Div(Role("dialog"), AriaLabelledBy(title), Class("rounded-xl bg-white p-6 shadow-xl"),
		H2(Ref(title), Class("text-lg font-semibold"), Text("Delete file?")),
		P(Class("text-slate-500"), Text("This cannot be undone.")),
		Button(AutoFocus(true), OnClick(func(tela.MouseEvent) { confirm() }), Text("Delete")),
	)
}
```

### Progress, with a value

```go
func Progress(percent float64) tela.Node {
	return Div(Role("progressbar"), AriaLabel("Upload"),
		AriaValueNow(percent), AriaValueMin(0), AriaValueMax(100),
		Class("h-2 w-64 rounded-full bg-slate-200"),
		Div(Class("h-2 rounded-full bg-indigo-500"), Style(tela.Width(float32(percent)*2.56))),
	)
}
```

## Labels

[`Label`](https://pkg.go.dev/github.com/kuronosu/tela/h#Label) names a text field and focuses it when clicked (see
[Forms and Text Input](Forms-and-Text-Input)). For anything else, use
[`AriaLabel`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaLabel) or [`AriaLabelledBy`](https://pkg.go.dev/github.com/kuronosu/tela/h#AriaLabelledBy). Mark decorative images with `Alt("")`: the
semantics tree leaves them out; [`Alt`](https://pkg.go.dev/github.com/kuronosu/tela/h#Alt) panics on elements that are not an
`Img`.

## Looking at the tree

`tela inspect` prints the tree as a **Playwright aria snapshot**, one line per
role, with the accessible name and the states:

```yaml
- heading "Settings" [level=1]
- switch "Email notifications" [checked]
- button "Save changes" [disabled]
```

From a test, [`App.AriaSnapshot`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.AriaSnapshot) returns the same text,
[`App.ExpectAria`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.ExpectAria) compares it and [`App.AriaGolden`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#App.AriaGolden) stores long ones
in a file. The headless [`telatest.AriaSnapshot`](https://pkg.go.dev/github.com/kuronosu/tela/telatest#AriaSnapshot) works without a test. See
[Testing](Testing) and [CLI](CLI).

Queries use the same tree: `telatest.ByRole("switch", "Wi-Fi")` finds the
switch above by what an assistive technology would announce, which is why they
survive restyling.

## Keyboard access

A `Button` is focusable and activates with Enter and Space. Any other element
becomes focusable with [`TabIndex`](https://pkg.go.dev/github.com/kuronosu/tela/h#TabIndex), and you handle the keys with
[`OnKeyDown`](https://pkg.go.dev/github.com/kuronosu/tela/h#OnKeyDown); see [Events](Events#keyboard). The `focus-visible:` variant draws
the focus ring only for keyboard focus. Dev mode warns when Tab reaches an
element with neither a role nor a name.

## Checking a screen

[`tela check` and `tela verify`](CLI#tela-check-and-tela-verify) look for missing
names and states, low contrast, small targets and focus problems, and
[`App.ExpectAccessible`](Testing#checking-accessibility) does it in a test.
