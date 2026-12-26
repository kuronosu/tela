# Kit: ready-made components

Package [`kit`](https://pkg.go.dev/github.com/kuronosu/tela/kit) is the layer an
app is written with: styled components in the look of
[shadcn/ui](https://ui.shadcn.com) (style "new-york-v4"), built on the behavior hooks of [`aria`](Aria) and the classes of
[`h`](Elements-and-Props). A button, a card, a select, a dialog, a calendar, a
table: each is one struct, with the keyboard, focus and accessibility the `aria`
hooks give it, and a look that follows the [theme tokens](Theming), the color
scheme and your own recipes.

```go
import "github.com/kuronosu/tela/kit"
```

![The kit gallery: the Introduction](https://raw.githubusercontent.com/kuronosu/tela/main/docs/images/kit.png)

The whole kit is on show [in your browser](https://telaui.dev/examples/kit/): it is
[`examples/kit`](https://github.com/kuronosu/tela/tree/main/examples/kit), a
gallery that opens on an Introduction and has a page per component, light and dark, in
the default style and in a second one made of a few edits (see
[Customization](#customization-in-three-levels)), and in English, Spanish and
Arabic (the header's Language menu; Arabic lays the whole window out right to left).
Run it with `go run ./examples/kit`, or render one page with
`tela snapshot --preview Calendar ./examples/kit`.

## A first screen

```go
import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

func Login() tela.Node {
	email, setEmail := tela.UseState("")
	return Div(Class("flex min-h-screen items-center justify-center"),
		kit.Card{
			Class:       "w-full max-w-sm",
			TitleLevel:  2,
			Title:       "Login to your account",
			Description: "Enter your email below to login.",
			Children: kit.Field{Label: "Email",
				Children: kit.Input{Type: "email", Value: &email, OnValueChange: setEmail.Set}},
			Footer: kit.Button{Class: "w-full", Text: "Login"},
		})
}

func main() {
	tela.Main(kit.App(tela.App{Title: "Login", Root: tela.C(Login)}))
}
```

`kit.App` gives the window what the components need: the kit's theme, unless the
app sets a `Theme`, and the colors `bg-background text-foreground` under its
`RootClass`. Without it the window is white with black text in dark mode too. Every
class of the kit is a token (`bg-primary`, `text-muted-foreground`,
`border-input`), so the page follows light and dark with no `dark:` classes of yours.

## The shape of a component

Every component is a [struct component](Hooks): its props are the fields of the
struct and `Build` returns its element. The same few fields mean the same on
every component:

| Field | Meaning |
|---|---|
| `Class` | Classes added to the root element after the component's own. Tela applies classes last-wins, so `Class: "w-full"` or `Class: "rounded-full"` overrides the look with no tailwind-merge. The `Class` of a part is named after it: `HeaderClass`, `FooterClass`, `ContentClass`. |
| `Props` | A `tela.Child` with more props for the root element: `h.Key`, `h.TestID`, `h.AriaLabel`, `h.OnMouseEnter(...)`. It takes one value: for several, merge them with `tela.MergeProps(h.TestID("save"), h.OnMouseEnter(warm))`. |
| `Text`, `Children` | `Text` is the label of a `Button`, `Badge`, `Toggle`, `Label` or `Tooltip`, a string. `Children` (`Content` in a `Tooltip`) is the content as a `tela.Component`; in those it is drawn in place of `Text`, for a label that is more than text. |
| Slots | A component with several parts has a `tela.Component` field for each (`kit.Card` has `Action`, `Children` and `Footer`); `nil` leaves it out. A slot that is nearly always text is a `string`, empty to leave it out (`Title`, `Description`, a `Field`'s `Label` and `Error`, a `Separator`'s `Caption`), with a second field for a component in its place: `TitleContent`, `DescriptionContent`, `CaptionContent`. |
| Items | Components that choose take their options as a slice of structs, generic over the key: `kit.Tabs[K]{Tabs: []kit.Tab[K]{...}}`, `kit.Select[K]{Items: []kit.SelectItem[K]{...}}`, `kit.RadioGroup[K]`, `kit.ToggleGroup[K]`, and the menus' `[]kit.MenuItem[K]`. |
| Behavior fields | Named after the HTML or React prop: `Disabled`, `OnClick`, `Type`, `Placeholder`, `Name`, `ID`, `ReadOnly`, `AutoFocus`, `MaxLength`, `Invalid`, `AriaLabel`. |
| `Variant`, `Size` | Choose among the looks of the recipe: `kit.Outline`, `kit.Ghost`, `kit.Destructive`; `kit.Sm`, `kit.Lg`, `kit.Icon`. |
| Icons | Every icon a component draws is a `tela.Icon` field (`Button.Icon` and `IconEnd`, `Badge.Icon`, `Select.Icon`), so you use the set you like, such as [`icons/lucide`](Icons). Where shadcn draws an icon itself, the field has Lucide's as its default. |

A struct component compares its fields to skip a build, and one with a func field
(`OnClick`, set or not) or a slice cannot be compared, so it builds on every parent
build. That is cheap. When it matters, put it in a component of your own whose fields
can be compared: a [`tela.Callback`](Hooks#memoization-usememo-useonce-usecallback-useref)
in place of the func.

A kit component is a `tela.Node`, like any struct component: a function or a
`Build` returns it as it is, `return kit.Button{...}`, and `Fragment` is only for
several siblings.

## Controlled and uncontrolled

A component with a value follows one rule, whatever the value is. Give a
pointer to your state to control it, a default to leave it to the component, and
a callback to be told of changes:

```go
name, setName := tela.UseState("")
kit.Input{Value: &name, OnValueChange: setName.Set} // controlled
kit.Input{DefaultValue: "Ana"}                      // uncontrolled
```

| For | Fields |
|---|---|
| A string | `Value *string`, `DefaultValue`, `OnValueChange func(string)` |
| On or off | `Checked *bool`, `DefaultChecked`, `OnCheckedChange func(bool)`; `Pressed` for a `Toggle` |
| Open or closed | `Open *bool`, `DefaultOpen`, `OnOpenChange func(bool)`; `BindOpen` is the first and the last in one |
| A choice among keys | `Value *K`, `DefaultValue *K`, `OnValueChange func(K)` (`new("pro")`; nil is no default, so the zero key can be a real one) |
| Several choices | `aria.Selection[K]`: `Selected`, `DefaultSelected`, `OnSelectionChange` |
| A number, a date, a color | `Value *float64` (`*T` in a `NumberInput[T]`), `*aria.Date`, `*aria.DateRange`, `*tela.Color`, the same three names. `DefaultValue` is a pointer where the zero value is a valid one (`Slider`: `new(0.0)`; `ColorPicker`, `ColorInput`: `new(tela.Hex("#6366f1"))`, nil is opaque black) and a plain value where the zero means none (`aria.Date`, `aria.DateRange`) and in a `NumberInput` |

In dev mode a controlled value without its callback says so when the user changes
it: the control would go back to what it had, with nothing to explain it.

### Bind

`Bind` is the value and its change in one field. It takes a `*tela.Value`, or a
[`tela.Binding`](https://pkg.go.dev/github.com/kuronosu/tela#Binding) to one field of the struct in a `Value`, which
[`Value.Field`](API-Reference-tela#func-value-field) makes. A form is then one value, with no setter for each field:

```go
type Account struct {
	Name string
	News bool
	Plan string
}

form := tela.UseValue(Account{Plan: "free"})

kit.Input{Bind: form.Field(func(a *Account) *string { return &a.Name })}
kit.Switch{Bind: form.Field(func(a *Account) *bool { return &a.News })}
kit.Select[string]{Items: plans, Bind: form.Field(func(a *Account) *string { return &a.Plan })}

save := func() { store(form.Get()) }
```

The controls with a `Bind` are `Input`, `Textarea`, `NumberInput`, `Checkbox`, `Switch`, `Toggle`,
`Slider`, `Select`, `RadioGroup`, `ToggleGroup`, `Tabs` and the calendars and pickers.
The control reads the value, not the component that holds it, which builds only if it
calls `form.Get()` itself; an `Input` or a `Textarea` with a whole `*tela.Value[string]`
builds nothing at a key. The callback (`OnValueChange`...) may be given too, to be told
of the user's changes. `Value` with `Bind` panics.

The function returns the address of a field of the struct it gets, a nested one too.
What a slice, a map or a pointer leads to belongs to the value on show and panics:
change it with `Update`, on a copy. A type of your own with `Get` and `Set` is a
`Binding` too, such as one that shows a number as text.

### BindOpen and BindChecked

What opens and closes has `BindOpen`, in place of `Open` and `OnOpenChange`:
`Dialog`, `AlertDialog`, `Popover`, `Tooltip`, `DropdownMenu`, `ContextMenu`,
`Menubar`, `Select`, `DatePicker`, `DateRangePicker` and `ColorInput`. The app
opens or closes it by setting the value, and opening builds the component and not
the one that holds the `Value`:

```go
open := tela.UseValue(false)

kit.Button{Text: "Welcome", OnClick: func() { open.Set(true) }}
kit.Dialog{BindOpen: open, Title: "Welcome"}
```

A `Menubar` holds the `Key` of the open menu, so its `BindOpen` is a binding of
that type, with the zero value when none is open. No menu may have the zero value
as its `Key`.

In a menu, a checkbox item takes `BindChecked` and a radio group takes `Bind`,
which holds the `Key` of the chosen item:

```go
bars := tela.UseValue(true)
theme := tela.UseValue("light")

[]kit.MenuItem[string]{
	{Kind: kit.MenuCheckbox, Key: "bars", Label: "Status bar", BindChecked: bars},
	{Kind: kit.MenuRadioGroup, Key: "theme", Bind: theme, Items: []kit.MenuItem[string]{
		{Key: "light", Label: "Light"}, {Key: "dark", Label: "Dark"},
	}},
}
```

## Overlays and trigger slots

A `Dialog`, `AlertDialog`, `Popover` and `Tooltip`, and the menus, selects and
pickers that open something, have a `Trigger` slot: the element that opens them.
One rule makes every trigger slot work, Radix's `asChild`: the overlay needs to
put props on the element that opens it (the press, `aria-expanded`, the ref it is
placed against, a tooltip's hover), and it does not wrap the trigger in an element
of its own. A `Trigger` is a component with one method,
`WithTriggerProps(tela.Prop) tela.Component`, that merges the props into its root
element.

- `kit.Button` is a `Trigger`, as is every kit component that says so.
- A component of yours becomes one by adding the method.
- Any other element is made one with `kit.TriggerFunc`, which hands you the props:

```go
kit.Popover{
	Trigger: kit.TriggerFunc(func(p tela.Prop) tela.Node {
		return Button(p, Class("rounded-full"), AriaLabel("Account"), kit.Avatar{Fallback: "MT"})
	}),
	Children: Profile{},
}
```

The button you wrote is the one a screen reader finds, with its name and its tab
stop. `Disabled` on the overlay, or on a trigger of the kit, disables both. In a
`TriggerFunc`, put a `Disabled` of the element after `p`, which sets `disabled` too.
A `Loading` button opens nothing; `kit.LoadingTrigger` does the same for a busy
element that is not a `kit.Button`.

## Customization, in three levels

**1. Theme tokens.** `kit.Theme()` is shadcn's neutral theme with a 10 px radius.
Change its colors and every component follows:

```go
theme := kit.Theme()
theme.Colors["primary"] = tela.SchemeColor{Light: tela.Hex("#4f46e5"), Dark: tela.Hex("#818cf8")}
tela.Main(kit.App(tela.App{Title: "Notes", Root: Notes{}, Theme: &theme}))
```

**2. Recipes.** The whole look of a component is data. `kit.Style` has one struct
of class strings per component (`ButtonStyle`, `CardStyle`...), with a `Root` for
the root element and a field for each other part, variant and size.
`kit.DefaultStyle()` returns a copy of the defaults to edit, and
`kit.StyleProvider` applies the edited one to a subtree, as `h.Scheme` does for the
color scheme. A worked example, the "Rounded" style of the gallery in short:

```go
// Build the style once, never edit it after giving it to a provider.
var rounded = func() *kit.Style {
	s := kit.DefaultStyle()

	// Edit a string: pill buttons.
	s.Button.Root = strings.ReplaceAll(s.Button.Root, "rounded-md", "rounded-full")
	for size, classes := range s.Button.Sizes {
		s.Button.Sizes[size] = strings.ReplaceAll(classes, "rounded-md", "rounded-full")
	}

	// Change a variant, and add a new one: a variant is valid when the
	// active recipe defines it, so "glass" is a variant of every Button below.
	s.Button.Variants[kit.Default] = "bg-violet-600 text-white hover:bg-violet-600/90"
	s.Button.Variants["glass"] = "bg-white/10 text-white backdrop-blur hover:bg-white/20"

	// Parts: a bigger corner and a colored indicator.
	s.Card.Root = strings.ReplaceAll(s.Card.Root, "rounded-xl", "rounded-3xl")
	s.Progress.Indicator = "h-full w-full flex-1 bg-linear-to-r from-violet-500 to-fuchsia-500 transition-all"
	return &s
}()

func App() tela.Node {
	return kit.StyleProvider{Style: rounded, Children: Dashboard{}}
}
```

```go
kit.Button{Variant: "glass", Text: "Share"} // defined by the recipe above
kit.Button{Variant: "glas"}                 // dev mode panics: did you mean "glass"?
```

A `Variant` or `Size` the active recipe does not define panics in dev mode,
naming the ones it does and the closest, and uses the default look otherwise.
Components of your own read the active style with `kit.UseStyle()`. Part names
are public API; the class strings are defaults and may change with the look. See
[`examples/kit/styles.go`](https://github.com/kuronosu/tela/blob/main/examples/kit/styles.go)
for edits that restyle every component.

The default strings are shadcn/ui's own (from the commit `kit.ShadcnCommit`), with
the translations Tela needs: `data-[state=checked]:` is `checked:` or an `aria-*:`
variant, `[&_svg]:` classes sit on the icon slot, and a border with no color is
`border-border`.

**3. Per instance.** `Class`, the `Class` of a part, `Props` and the icon slots
change one component:

```go
kit.Card{Class: "w-full max-w-sm", HeaderClass: "pb-6 border-b", TitleLevel: 2, Title: "Billing"}
```

Plain classes apply last-wins and a class with a variant (`hover:`, `dark:`,
`aria-invalid:`) comes after every plain one, as in Tailwind's stylesheet, so
an instance `Class: "bg-red-600"` does not remove a recipe's `hover:` class
(the same as tailwind-merge does in shadcn's `cn`).

## Forms: `Field`

A `kit.Field` ties a label, a control, help text and an error together: the label
names the control and focuses it when clicked, and the control is described by
the error or the help text, and is marked invalid while an error shows.

```go
kit.Field{Label: "Email", Description: "We never share it.", Error: errs.Email,
	Children: kit.Input{Type: "email", Value: &email, OnValueChange: setEmail.Set}}
```

`Input`, `Textarea`, `NumberInput`, `FileInput`, `Select`, `DatePicker`, `DateRangePicker`, `ColorInput`,
`Checkbox` and `Switch` take the field's id (a `ColorPicker` gives it to its hex
field and is named by the label); a `RadioGroup` or a `ToggleGroup` is named by the
label, and a `RadioGroup` takes the description and the invalid state too.
`Orientation: kit.Horizontal` puts a checkbox or switch beside its label, the
control first; `ControlAfter: true` puts it after the label and the description,
as in shadcn's switch rows (a Vertical field ignores it).

```go
kit.Field{Orientation: kit.Horizontal, ControlAfter: true, Class: "items-center gap-6",
	Label: "Marketing emails", Description: "News about new features.",
	Children: kit.Switch{Checked: &on, OnCheckedChange: setOn.Set}}
```

`LabelEnd` and `DescriptionEnd` are slots at the end of the label's line and of the
description's (a link, a counter); `LabelContent` and `DescriptionContent` replace the
text with rich content (`Label` and `Description` still name and describe the
control).

```go
kit.Field{Label: "Password", LabelEnd: kit.Button{Variant: kit.Link, Size: kit.Sm, Class: "h-auto p-0", Text: "Forgot password?"},
	Children: kit.Input{Type: "password"}}
```

### Forms that check themselves: `UseForm`

[`kit.UseForm`](https://pkg.go.dev/github.com/kuronosu/tela/kit#UseForm) holds the values of a form, a struct, and knows which errors to show. The
rules are a func over the whole struct, plain Go: a field is its address, and one
rule may look at two fields.

```go
type Account struct{ Email, Password, Repeat string }

func (a *Account) Check(e *form.Errors) {
	if !strings.Contains(a.Email, "@") {
		e.Add(&a.Email, "Write a full e-mail address.")
	}
	if a.Repeat != a.Password {
		e.Add(&a.Repeat, "The passwords are different.")
	}
}

func signUp() tela.Node {
	account := kit.UseForm(Account{}, (*Account).Check)
	email := account.Field(func(a *Account) *string { return &a.Email })
	password := account.Field(func(a *Account) *string { return &a.Password })
	repeat := account.Field(func(a *Account) *string { return &a.Repeat })
	return Form(account.OnSubmit(func(a Account) { save(a) }), // nothing is wrong with a
		kit.Field{Label: "E-mail", Error: email.Error(), Children: kit.Input{Bind: email}},
		kit.Field{Label: "Password", Error: password.Error(), Children: kit.Input{Type: "password", Bind: password}},
		kit.Field{Label: "Repeat it", Error: repeat.Error(), Children: kit.Input{Type: "password", Bind: repeat}},
		kit.Button{Type: "submit", Text: "Create account"})
}
```

- **When an error shows:** when the user leaves a field that they changed, and for
  every field when they try to send the form, which focuses the first that is
  wrong. From then on it follows what is typed. Leave the submit button enabled:
  pressing it says what is missing. An error that no `Field` shows is a warning
  in dev mode.
- **Rules that depend on the screen**, such as the language or a limit, are a func
  that captures them: `func(a *Account, e *form.Errors) { a.Check(e); ... }`.
- **The answer of a server** goes to `account.Refuse(err)`, which shows the messages of
  a `*web.Error` at their fields until they are edited, and returns the error when
  there is more to say. For one field, `email.Refuse("Somebody has this address.")`.
  Give the submit button `Loading` while you wait, so that the form is sent once.
- **The same rules in the server:** package [`form`](https://pkg.go.dev/github.com/kuronosu/tela/form) has nothing of a screen. See
  [Web Apps](Web-Apps#the-same-rules-in-the-page-and-the-server).
- **Other values:** `Reset(values)` starts again, `Update` changes some,
  `Latest()` reads them in a handler.
- **Typing builds** the controls and what reads `Get`; the component that called
  `UseForm` builds only when an error comes or goes.

A control that is not of `kit` reads `Get` and calls `Set`, and its error shows when
the form is sent.

The Next of a form in steps is a `Validate` of the fields of the step: it shows their
errors, and says whether there are none. A list counts with its rows, and `Validate()`
is for the whole form.

```go
if step == 0 {
	return Form(send, Key("who"),
		kit.Field{Label: "E-mail", Error: email.Error(), Children: kit.Input{Bind: email}},
		kit.Button{Type: "button", Text: "Next", OnClick: func() {
			if account.Validate(email) {
				setStep.Set(1)
			}
		}})
}
return Form(send, Key("password"), // another Key, or the Next becomes the submit button in the middle of its click
	kit.Field{Label: "Password", Error: password.Error(), Children: kit.Input{Type: "password", Bind: password}},
	kit.Button{Type: "submit", Text: "Create account"})
```

#### Rows: `Form.List`

The rows of a slice are fields too. In the rules an element is its address in the
slice (the variable of a `range` is a copy), and `Form.List` edits it row by row:

```go
type Line struct {
	Product string
	Qty     int
}

type Order struct {
	Customer string
	Lines    []Line
}

func (o *Order) Check(e *form.Errors) {
	if len(o.Lines) == 0 {
		e.Add(&o.Lines, "Add a product.")
	}
	for i := range o.Lines {
		if o.Lines[i].Product == "" {
			e.Add(&o.Lines[i].Product, "Write the product.")
		}
	}
}

func order() tela.Node {
	f := kit.UseForm(Order{Lines: []Line{{Qty: 1}}}, (*Order).Check)
	lines := f.List(func(o *Order) *[]Line { return &o.Lines })
	var rows []tela.Node
	for i := range lines.Len() {
		product := lines.Field(i, func(l *Line) *string { return &l.Product })
		qty := lines.Field(i, func(l *Line) *int { return &l.Qty })
		rows = append(rows, Div(Key(lines.Key(i)),
			kit.Field{Label: "Product", Error: product.Error(), Children: kit.Input{Bind: product}},
			kit.Field{Label: "Quantity", Error: qty.Error(), Children: kit.NumberInput[int]{Bind: qty, Min: new(1)}},
			kit.Button{Type: "button", Text: "Remove", OnClick: func() { lines.Remove(i) }}))
	}
	return Form(f.OnSubmit(func(o Order) { send(o) }),
		Nodes(rows),
		kit.Field{Error: lines.Error(), Children: kit.Button{Type: "button", Text: "Add a product", OnClick: func() { lines.Add(Line{Qty: 1}) }}},
		kit.Button{Type: "submit", Text: "Send"})
}
```

- **The errors go with their row**, and so does what the user did in it, when
  `Add`, `Remove(i)` and `Move(from, to)` change the list. `lines.Key(i)` is the row's
  `Key`, so that its controls and the focus go with it too (`Range` would key it by
  its index). `lines.Error()` is what is wrong with the list as a whole.
- **A server names a row** by its index in what was sent, `"lines.2.product"`, as
  `form.Errors.Fields` does. `Refuse` finds the row where it is now.
- **`Update` and `Reset`** may change the slice as well. The form then takes the row
  at each index for the one that was there: the ones left over are gone, and the
  ones past the end are new.
- **Typing builds** neither the form nor its rows. `f.Get().Lines` in place of
  `lines.Len()` would build them at every key.
- **A row may be a component** with `lines` (a `*kit.FormList[Line]`) and `i` as its
  fields. It does not know the form, so it works in any that has such a list.

A row may have a list of its own, with the same rules at any depth. With
`Notes []Note` in `Line`:

```go
notes := lines.List(i, func(l *Line) *[]Note { return &l.Notes })
for j := range notes.Len() {
	text := notes.Field(j, func(n *Note) *string { return &n.Text })
	...
}
```

In the rules it is `&o.Lines[i].Notes[j].Text`, and for a server
`"lines.2.notes.0.text"`.

### A group of controls: `FieldSet`

A `Field`'s label is for one control. To caption several, or to give a
`RadioGroup` or a `ToggleGroup` a legend, use `kit.FieldSet` (shadcn's FieldSet,
FieldLegend and FieldDescription). It is a `group` named by its legend and
described by its description; a `RadioGroup` or `ToggleGroup` inside takes its
name from the legend, so it needs no `AriaLabel`.

```go
kit.FieldSet{Legend: "Theme", LegendVariant: kit.LegendVariantLabel,
	Description: "Pick how the app looks.", // optional
	Children: kit.RadioGroup[string]{Items: themes, Value: &theme, OnValueChange: setTheme.Set}}
```

Give several children as `h.Fragment(...)`: they are a column with a 24 px gap
(12 px for a `RadioGroup` given directly). `LegendVariantLegend`, the default,
is a title; `LegendVariantLabel` has the size of a field's label. shadcn's
`FieldGroup` has no component: a `FieldSet` is already a column of fields, and
elsewhere `h.Div(h.Class("flex w-full flex-col gap-7"), ...)` is the same.

## Toasts

There is no component to place: a `kit.Toaster` goes once around the app, and
any component below it gets a handle with `kit.UseToast()`. The handle is
comparable and every method is safe from any goroutine; there is no global.

```go
tela.Main(kit.App(tela.App{Title: "Notes", Root: kit.Toaster{Children: Notes{}}}))

toast := kit.UseToast()
id := toast.Loading("Uploading...")
go func() { upload(); toast.Success("Uploaded", kit.ToastReplace(id)) }()
```

A toast takes options: `kit.ToastDescription` (a second line), `kit.ToastAction` (a
button), `kit.ToastDuration` (4 seconds by default; `kit.ToastForever` keeps it),
`kit.ToastOnDismiss` and `kit.ToastOnAutoClose`. The `Toaster` has the `Position`
(`kit.ToastBottomRight` by default), the `Duration` of every toast, `VisibleToasts`
(3 by default), `Expand` and `CloseButton`.

## The components

### Display

`Alert` a callout with an icon, a title and a description; `Avatar` a round
picture with a fallback, and `AvatarGroup` a row of them that overlap, with a
"+N"; `Badge` a small label, with tones (`Success`, `Warning`, `Info`) and a
`Dot`; `Card` a surface with slots; `Label`; `Separator`, with an optional
`Caption`; `Skeleton` a pulsing placeholder; `Markdown`, which renders CommonMark
with GitHub's extensions (tables, task lists, strikethrough, autolinks,
footnotes) in the theme's tokens.

```go
kit.Alert{Variant: kit.Destructive, Icon: lucide.CircleAlert, Title: "Payment failed", Description: "Your card was declined.",
	Action: kit.Button{Size: kit.Xs, Variant: kit.Outline, Text: "Retry"}} // Action: a button at the top end corner
kit.Avatar{Fallback: "MT", Size: kit.Lg}
kit.Avatar{Name: "Mei Tanaka", Color: kit.AvatarAuto} // "MT" on a color chosen by the name
kit.AvatarGroup{Max: 3, Avatars: []kit.Avatar{{Name: "Mei Tanaka"}, {Name: "Ada Lovelace"}, {Name: "Alan Turing"}, {Name: "Grace Hopper"}}}
kit.Badge{Variant: kit.Secondary, Icon: lucide.Check, Text: "Verified"}
kit.Badge{Variant: kit.Success, Dot: true, Text: "Active"}
kit.Separator{Caption: "Or continue with"}
kit.Separator{Caption: "Yesterday", CaptionAlign: kit.CaptionStart} // or CaptionEnd
kit.Card{TitleLevel: 2, Title: "Notifications", Description: "3 unread.", Children: list, Footer: markRead}
kit.Separator{Orientation: kit.Vertical}
kit.Skeleton{Class: "h-4 w-[250px]"}
```

A `Card`'s `Title` is a `div`, as in shadcn; `TitleLevel` from 1 to 6 makes it an
`h1` to `h6` with the same classes.

```go
kit.Markdown{Source: note.Body, OnLink: openLink, OnToggleTask: note.Toggle}
```

A `Markdown` link calls `OnLink`, or else opens with `tela.OpenURL`. Images come
only from `tela.Assets` (Tela fetches nothing over the network), and raw HTML is
shown as text, so a document from outside the app is safe to show. A task list is
read-only unless `OnToggleTask` is set, and code blocks have no syntax
highlighting.

Footnotes (`text[^1]` and `[^1]: the note`) are raised numbers that link to a
"Footnotes" region at the end, and each note links back. Each heading has the
anchor that GitHub gives it, so a table of contents such as
`[Install](#install-on-linux)` works: the link moves the focus to the heading and
scrolls it to the top, without calling `OnLink`. A `#...` that names no heading
of the document is a link like any other.

`UseMarkdown` parses a document for more than showing it: `Headings` has the level,
the text and the anchor of each heading, and `ScrollTo` goes to one as a link does.

```go
doc := kit.UseMarkdown(guide)
return Div(Class("flex"),
	Div(Role("navigation"), AriaLabel("Contents"), MapKeyed(doc.Headings(),
		func(h kit.MarkdownHeading) string { return h.Anchor },
		func(h kit.MarkdownHeading) tela.Node {
			return kit.Button{Variant: kit.Link, OnClick: func() { doc.ScrollTo(h.Anchor) }, Text: h.Text}
		})),
	kit.Markdown{Doc: doc},
)
```

To open the app at the heading of a link, call it from an effect:
`tela.UseEffectDo(func() { doc.ScrollTo(loc.Hash) }, loc.Hash)`. It returns false for an
anchor that the document does not have.

### Buttons and choices

`Button` (six variants, eight sizes, `Icon` and `IconEnd`, and `Loading`: a spinner
in place of the icon, `aria-busy`, presses ignored, the width kept), `Toggle` a button that
stays pressed, `ToggleGroup` the segmented control and the toolbar, `Checkbox`,
`Switch`, `RadioGroup` (with `Render` to draw the options yourself), `Slider`
(one knob or several, vertical too) and `Progress`.

```go
kit.Button{Variant: kit.Outline, Size: kit.Sm, Icon: lucide.Plus, OnClick: add, Text: "Add"}
kit.Toggle{Variant: kit.Outline, Icon: lucide.Bold, AriaLabel: "Bold", Pressed: &bold, OnPressedChange: setBold.Set}
kit.ToggleGroup[string]{AriaLabel: "View", DisallowEmptySelection: true, Value: &view, OnValueChange: setView.Set,
	Items: []kit.ToggleGroupItem[string]{{Value: "list", Label: "List"}, {Value: "grid", Label: "Grid"}}}
kit.Checkbox{Checked: &agree, OnCheckedChange: setAgree.Set, AriaLabel: "Accept the terms"}
kit.Checkbox{Checked: &all, Indeterminate: some && !all, OnCheckedChange: selectAll, AriaLabel: "Select all"} // a dash while only some are
kit.Switch{Checked: &wifi, OnCheckedChange: setWifi.Set, AriaLabel: "Wi-Fi"}
kit.RadioGroup[string]{AriaLabel: "Plan", Value: &plan, OnValueChange: setPlan.Set,
	Items: []kit.RadioItem[string]{{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro", Description: "For teams."}}}
kit.Slider{Value: &volume, OnValueChange: setVolume.Set, Max: 100, Step: 5, AriaLabel: "Volume"}
kit.Progress{Value: 62, AriaLabel: "Storage used"}
```

With a `Name`, a checkbox, a switch, a radio group and a `Select` are fields of a form of
[`web.SubmitTo`](Web-Apps#forms), also in a page without the program. So is the file of a
[`kit.FileInput{Name: "photo"}`](Web-Apps#files), which is only for such a form: elsewhere
ask for a file with `desktop.OpenFile`.

A value that changes many times a second goes in a deferred form, read later
than the component's build. `Progress.ValueFn` is read when the bar is painted
and when the semantics tree is built, so a download or a tween moves the bar,
and its `aria-valuenow`, without building anything. `Slider.ValueSource` takes the
`tela.Value` that something else moves, such as the time of a player, and the knob
follows it by repainting; `OnValueChange` stores in it what the user asks for.
`ToggleGroup.ValueFn` (and
`SelectedFn`) is read in the group's own build, so a choice kept in a
`tela.Value` rebuilds the group and not the component that holds it; its
`Indicator`, drawn in the item that is on, slides there with a `LayoutID`.

```go
done := tela.UseValue(0.0) // the download's goroutine calls done.Set(percent)
kit.Progress{ValueFn: done.Get, AriaLabel: "Download"}

view := tela.UseValue("list") // read by the content, not here
kit.ToggleGroup[string]{AriaLabel: "View", ValueFn: view.Get, OnValueChange: view.Set, DisallowEmptySelection: true,
	Indicator: Div(Class("absolute inset-0 -z-10 rounded-md bg-background shadow-sm"), LayoutID("view-pill")),
	Items: []kit.ToggleGroupItem[string]{{Value: "list", Label: "List"}, {Value: "grid", Label: "Grid"}}}
```

### Text and selection

`Input`, `Textarea`, `NumberInput` ([below](#numbers-numberinput)), `FileInput`, `Field`, `Select`.

```go
kit.Input{Placeholder: "Search...", AriaLabel: "Search", Value: &q, OnValueChange: setQ.Set}
kit.Input{Icon: lucide.Search, Placeholder: "Search...", AriaLabel: "Search", Class: "max-w-sm"} // IconEnd too; Class is the wrapper's
kit.Input{Type: "password", AriaLabel: "Password", EndContent: kit.Button{Variant: kit.Ghost, Size: kit.IconXs, Icon: lucide.Eye, IconClass: "size-4", AriaLabel: "Show password"}} // a button inside the field; the field's end padding follows it, and IconEnd may go with it
kit.Textarea{Rows: 3, MaxLength: 140, Value: &msg, OnValueChange: setMsg.Set, AriaLabel: "Message"}
kit.Select[string]{Placeholder: "Select a fruit", Items: []kit.SelectItem[string]{
	{Value: "apple", Label: "Apple"}, {Value: "banana", Label: "Banana"}}}
```

### Numbers: `NumberInput`

A field for a number of any integer or float type, typed or stepped with its buttons
and the arrow keys:

```go
qty := tela.UseValue(1)
price := tela.UseValue(9.5)

kit.NumberInput[int]{Bind: qty, Min: new(1), Max: new(99), AriaLabel: "Quantity"}
kit.NumberInput[float64]{Bind: price, Min: new(0.0), Step: 0.5, AriaLabel: "Price"}
kit.NumberInput[int]{Bind: qty, Buttons: kit.NumberSides, AriaLabel: "Quantity"} // the minus and the plus at the sides
kit.NumberInput[int]{Bind: qty, Buttons: kit.NumberEnd, AriaLabel: "Quantity"}   // both at the end, side by side; kit.NumberStacked is the default
```

`BindOptional`, in place of `Bind`, is for a number that may be missing. It takes a
pointer, and nil is an empty field with its `Placeholder`:

```go
type Guest struct {
	Name string
	Age  *int // nil: not said
}

kit.NumberInput[int]{BindOptional: guest.Field(func(g *Guest) **int { return &g.Age }), Min: new(0), Placeholder: "Age"}
```

Emptying the field sets nil at once. A step from nothing goes to `Min`, or to 0
without one. Each change sets a new pointer, so yours is never written through.

- **`Min` and `Max`** are pointers because 0 is the most common limit; nil is none, and the
  ends of the type are always limits. A button that can go no further is disabled.
- **`Step`** is 1 when it is 0. The arrows and the buttons go to its multiples, from
  `Min` or from 0: with a `Step` of 5, 3 goes up to 5. Page Up and Page Down take ten
  steps, Home and End go to the limits. A button that is held goes on. The wheel
  does nothing, so scrolling the page changes no number. A typed number need not be a multiple.
- **Typing** takes only what a number may have, a paste too: no minus with a `Min` of 0, no
  decimals in an integer. The value follows each key that makes a number within the
  limits. What is out of them or unfinished stays as text until the user leaves the
  field or presses Enter; it is then put within the limits. An empty field goes
  back to its last number, but with `BindOptional`.
- **The language** says how the number is written and read: `1,250.5` in English,
  `1.250,5` in German, `١٬٢٥٠٫٥` in the Arabic of Egypt. It has the decimals that it needs,
  and at least those of `Step`: with 0.5, `1.0` and `1.5`. The point of a keypad works in
  every language: `1.5` in Spanish is read as `1,5`, and `1.500` as `1500`.
- **In a form** of [`web.SubmitTo`](Web-Apps), `Name` sends the number as JSON writes it, not its
  text (an empty one is nil in a `*int` of the request), and a form that worked gives the field its `DefaultValue` back.
- **`Class`** is the whole field's and **`InputClass`** the text's.

Where the user points with a finger ([`pointer-coarse:`](Styling#fingers-and-mice)) the
buttons are larger. For a screen that is used with one, `NumberSides` and `NumberEnd` are
the easier ones.

### Overlays and menus

`Dialog`, `AlertDialog`, `Popover`, `Tooltip`, `DropdownMenu`, `Menubar`,
`ContextMenu`. A dialog is modal (the page is inert, Tab stays inside, Escape and
a press on the scrim close it, the focus returns to the trigger); an alert dialog
is not closed by a press outside; a popover is not modal; a tooltip opens on
hover or keyboard focus and describes its trigger. A dialog draws its close button
(an X in the corner) unless `HideClose` is set.

```go
kit.Dialog{Trigger: kit.Button{Text: "Edit profile"}, Title: "Edit profile",
	Description: "Make changes here.", Children: form, Footer: save}
kit.AlertDialog{Trigger: kit.Button{Variant: kit.Outline, Text: "Delete"}, Title: "Are you sure?",
	Description: "This cannot be undone.", Action: "Delete", Destructive: true, OnAction: remove}
kit.Popover{Trigger: kit.Button{Text: "Dimensions"}, Align: "start", Children: dimensions}
kit.Tooltip{Trigger: kit.Button{Size: kit.Icon, Icon: lucide.Plus, AriaLabel: "Add"}, Text: "Add to library"}
```

The three menus take the same `[]kit.MenuItem[K]`: plain items (a label, an icon,
a shortcut that is only shown, a destructive variant), checkbox items, radio
groups, labels, separators, groups and submenus (`Kind: kit.MenuSub`, with the
submenu's `Items`).

```go
kit.DropdownMenu[string]{Trigger: kit.Button{Variant: kit.Outline, Text: "Account"}, Align: "start",
	Items: []kit.MenuItem[string]{
		{Kind: kit.MenuLabel, Label: "My account"},
		{Key: "profile", Label: "Profile", Shortcut: "Shift+Cmd+P"},
		{Kind: kit.MenuCheckbox, Key: "bars", Label: "Status bar", DefaultChecked: true},
		{Kind: kit.MenuSeparator},
		{Key: "logout", Label: "Log out", Variant: kit.Destructive},
	},
	OnSelect: func(key string) { run(key) }}
kit.Menubar[string]{AriaLabel: "Application", Menus: []kit.MenubarMenu[string]{{Key: "file", Label: "File", Items: fileItems}}}
kit.ContextMenu[string]{AriaLabel: "Page", Class: "h-40 w-72", Children: Text("Right click here"), Items: items}
```

`ContextMenu` and `Menubar` are drawn in the kit's look by default. `Native:
kit.NativeOn` asks for the OS's own menu where the platform has one (a context menu on
Windows and macOS; a window's menu bar only on Windows, with a title bar of the OS) and
keeps the drawn menu everywhere else; `tela.App{NativeMenus: true}` does it for every menu, and a menu's own `Native`
(`kit.NativeOn`, `kit.NativeOff`) wins. A native menu cannot show icons, the
destructive color or `KeepOpen`. See
[Desktop Integration](Desktop-Integration#native-menus).

`Menubar{AppMenu: true}` makes the bar the app's one menu bar (declare it once):
the OS's, through `desktop.AppMenuBar`, where native menus apply and the platform
has an app bar (macOS: the bar of every window; Windows: of every framed window),
and drawn where it is declared otherwise. `AppItems` are the items of macOS's app
menu after About (`Settings…`), and `MenubarMenu{Role: desktop.RoleEditMenu}` with no
`Items` is the OS's Edit menu (the Window menu likewise), left out of a drawn bar.
A per-window native `Menubar` is drawn on macOS. See
[the app's menu bar](Desktop-Integration#the-apps-menu-bar).

A drawn bar that is the window's bar (`AppMenu`, one drawn in place of the
native bar it asked for, or `ActivationKeys: true`) has the keys of Windows' and
GTK's bars on Windows and Linux: F10 and a lone Alt focus it, and every menu and
item gets an access key (`AccessKey: 'F'`, else the first free letter of its
label), underlined while Alt is held or the keyboard is in the bar, and always
with Windows' "Underline access keys when available"; Alt+F opens File from
anywhere, and an item's key in the open menu chooses it. Other menus use only
the items' own `AccessKey`. Any bar has typeahead on its buttons.

### Title bars

`TitleBar` and `WindowControls` are for a window that draws its own title bar: a
`Frameless` window (`tela.App` or `tela.Window`), or one on a Wayland desktop
whose compositor draws none (`tela.UseWindow().State().ClientSideDecorations`).
The bar is a drag area (`h.WindowDrag`): the OS moves, maximizes and opens the
window menu from it, and the buttons and fields you put in its `Leading`,
`Children` and `Trailing` slots stay clickable. The window
controls (minimize, maximize or restore, close) are real buttons with
`h.WindowControl`, so they act on click with no handler, named "Minimize",
"Maximize" (or "Restore" while the window is maximized) and "Close"; your `i18n`
catalogs translate these names, and `WindowControls` has a `...Label` field for each.

```go
func Notes() tela.Node {
	return Div(Class("flex h-screen flex-col"),
		kit.TitleBar{
			Title:    "Notes",
			Leading:  kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Menu, AriaLabel: "Menu"},
			Trailing: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Settings, AriaLabel: "Settings"},
		},
		Div(Class("min-h-0 grow"), content),
	)
}

// main: a frameless window.
tela.Main(kit.App(tela.App{Title: "Notes", Frameless: true, Root: tela.C(Notes)}))
```

The look is the platform's (`kit.Windows`: 32 px, the title at the start, flat
46 px buttons and a close button that turns red; `kit.GNOME`: a 47 px header bar
with the title centered and round buttons; `kit.MacOS`: the three dots at the
start), chosen by `runtime.GOOS`; `Variant` picks another, and the looks are
recipes (`Style.TitleBar`, `Style.WindowControls`) you can edit or add to. The bar
dims while the window is not focused and drops its outline while it is maximized
or fullscreen; under `h.Dir("rtl")` it mirrors. `Variant: kit.Plain`
is for an app with a design of its own: the platform's arrangement (`Look` picks
another) with no background, border or outline, so the surface under the bar
shows (give it one with `Class: "bg-sidebar"`), and ghost window controls that
follow the theme tokens (muted glyphs, an accent hover, a destructive hover on
close; small neutral dots on macOS). In a window with
[`TitleBarOverlay: true`](Windows-and-Desktop#a-title-bar-with-the-oss-buttons) the OS
keeps its own buttons over the bar (the traffic lights on macOS; minimize,
maximize and close on Windows 11): the bar reads
`State().TitleBarControls`, leaves that room free at the side they are on (the leading
slot starts after them), and draws no controls of its own, in every variant;
`WindowControls` alone draws nothing there. It does not hide itself: to show
it only where the OS draws no title bar, wrap it in
`If(tela.UseWindow().State().ClientSideDecorations, ...)`. `State` overrides the
window's state, for previews and tests (`tela snapshot` has no window: the bar is
focused and not maximized). The windows, the `h.WindowDrag` and `h.WindowControl`
props these components are made of, and what each platform does are in
[Windows and Desktop](Windows-and-Desktop#custom-title-bars).

### Data

`Tabs`, `Table`. A `Table[T]` shows rows of any type through columns, sorts by a
header (`aria-sort`, Enter and Space) and keeps in place its header, and its first
and last columns that are `Sticky`, when it scrolls.

```go
kit.Tabs[string]{DefaultValue: new("account"), Tabs: []kit.Tab[string]{
	{Value: "account", Label: "Account", Content: AccountForm{}},
	{Value: "password", Label: "Password", Content: PasswordForm{}}}}
kit.Table[Invoice]{Rows: invoices, RowKey: func(i Invoice) any { return i.ID }, Columns: []kit.Column[Invoice]{
	{Header: "Invoice", Sticky: true, Width: "120px", Cell: func(i Invoice) tela.Node { return Text(i.ID) },
		Sort: func(a, b Invoice) int { return strings.Compare(a.ID, b.ID) }},
	{Header: "Amount", Align: kit.AlignRight, Cell: showAmount, Sort: byAmount}}}
```

Pressing a header cycles ascending, descending and unsorted; `AlwaysSorted: true`
leaves out the unsorted step, `HideUnsortedIcon: true` hides the arrow of the
headers that are not sorted until the pointer is over them, and
`SortState{Direction: kit.Other}` shows a column sorted by an order of the app's own
(`aria-sort="other"`; the rows are not reordered). The variants
`aria-[sort=ascending]:`, `descending`, `other` and `none` style a header.

`Column.CellProps` puts props on a cell and `RowProps` on a whole row (a name, a
handler: events from the row's cells reach it).

A table builds every row. For thousands of them give `RowHeight`, the height of
each row (37 in the default style), and a height to the table (`Class: "h-96"`):
only the rows in view exist. The `Width` of its columns is then in px or `fr`, since
they cannot follow their content. Its footer and caption stay in view below the
rows; with `Sticky` columns they come after the last row, as in a table without
`RowHeight`.

### Dates and color

`Calendar` (one date) and `RangeCalendar` (a span) over `aria.Date` and
`aria.DateRange`, comparable days with no time or zone (the zero value is none),
with limits (`Min`, `Max`, `IsDateUnavailable`), several months and the names,
digits, first weekday and direction of the locale; `DatePicker` and
`DateRangePicker`, an outline button that opens a popover with the calendar.
`ColorPicker` chooses a `tela.Color` with an area for saturation and brightness, a
hue slider, an optional alpha slider, a hex field and swatches; `ColorInput` is
the same behind a button. (shadcn/ui has no color picker: its look is the kit's own.)

```go
day, setDay := tela.UseState(aria.Date{})
kit.Calendar{Value: &day, OnValueChange: setDay.Set, Min: aria.Today()}
kit.RangeCalendar{VisibleMonths: 2, OnValueChange: func(r aria.DateRange) { stay = r }}
kit.DatePicker{Value: &day, OnValueChange: setDay.Set, Placeholder: "Pick a date"}
kit.DateRangePicker{OnValueChange: func(r aria.DateRange) { stay = r }}
kit.ColorPicker{Value: &c, OnValueChange: setC.Set, Alpha: true, Swatches: []tela.Color{tela.Hex("#ef4444")}}
kit.ColorInput{DefaultValue: new(tela.Hex("#6366f1")), OnValueCommit: save}
```

### Video

`Video` is the controls over a `*video.Player` (see [Video](Video)): the app makes
the player with `video.UsePlayer` and passes it (`Player` is a `kit.VideoPlayer`, an
interface that a `*video.Player` satisfies, so `kit` does not import `video` and
the apps that show no video do not link its decoders). The picture keeps its ratio, and
over it are a big play button before the start and at the end, a buffering
spinner, and a bar with play and pause, the seek bar, the elapsed and total time
(`1:05 / 3:00`, and `h:mm:ss` over an hour), the mute button and the volume, and a
fullscreen button (the window's). The seek bar and the time follow the player
without building a component on a tick; dragging shows the time under the pointer
and seeks on release (while paused, as it goes). The bar hides after 2.5 seconds
without the pointer moving while the video plays (`HideDelay`; not while it is
paused, under the pointer, with the keyboard focus on one of its controls or being
dragged; a shortcut's key does not keep it) and fades, at once with `motion-reduce`. An `Err` of the player shows its message with a
"Try again" button (`role="alert"`).

```go
p := video.UsePlayer(video.Path("trailer.webm"), video.Muted(true))
kit.Video{Player: p, Title: "Trailer", Class: "w-[640px] rounded-xl"}
kit.Video{Player: p, HideDelay: -1, Action: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Captions, AriaLabel: "Captions"}}
```

The keys are a web player's: Space or K play and pause (Space on a button
presses it, on a slider's knob it plays), Left and Right 5 seconds, J and L 10,
Up and Down the volume, M mute, F fullscreen (Escape leaves it from anywhere in the player), Home and End,
and 0 to 9 jump to a tenth. A click on the picture plays and pauses, a double click
goes fullscreen. Fullscreen covers the window whatever `Class` says (it is not
applied then), keeps the focus inside the player, and ends with the player: one
that unmounts gives the window back. The seek bar is a slider with the time in words as its value
(`aria-valuetext` "1 minute 5 seconds of 3 minutes"); `Labels` and `Icons` replace
the text and the icons, `Action` is a slot at the bar's end, and `VideoStyle` has
the recipes (the overlay is white over black, in both color schemes, as the
picture is dark in both).

## Right to left

The recipes use logical classes (`ps-*`, `start-*`, `rounded-s-*`,
`text-start`) and `rtl:`, so an `h.Dir("rtl")` around the page mirrors every
component. The components whose arrow keys or drag follow the direction
(`Slider`, `Tabs`, `ToggleGroup`, `RadioGroup`, `Menubar`, `ColorPicker`,
`ColorInput` and the calendars) read it at their position with
[`tela.UseDirection`](https://pkg.go.dev/github.com/kuronosu/tela#UseDirection):
under `rtl`, ArrowLeft goes to the next item and a slider's minimum is at the
right. Their `Direction` field (`"ltr"` or `"rtl"`) overrides the direction
around them and sets it on their root.

```go
f := i18n.UseFormatter()
return Div(Dir(f.Dir().String()),
	kit.Tabs[string]{Tabs: tabs, AriaLabel: "Settings"}, // follows the locale
	kit.Slider{AriaLabel: "Volume", Direction: "ltr"},   // always left to right
)
```

The texts kit shows or says by itself (the date pickers' placeholder and month
buttons, a dialog's and a toast's close button, the alert dialog's Cancel and
Continue, the buttons of a number field, the color picker, the footnotes of a
`Markdown`, the window controls, the video controls) are built-in labels
([`tela.Labels`](https://pkg.go.dev/github.com/kuronosu/tela#Labels)), in English
until your `i18n` catalogs translate them. Most are also a field of their component
(`Placeholder`, `CloseLabel`, `Cancel`, `Action`...). The gallery's **Internationalization** page
shows catalogs, plurals and formats next to the date picker with its labels from the
catalog (`tela dev --preview Internationalization ./examples/kit`), and the Language
menu in its header turns every other page into Spanish or right-to-left Arabic; see
[Internationalization](Internationalization).

## Testing a screen made of kit components

Components keep the roles and names a screen reader reads, so tests find them the
same way ([Testing](Testing)):

```go
a := telatest.Mount(t, tela.C(Login), telatest.FromApp(App))
a.Fill(telatest.ByRole("textbox", "Email"), "mei@example.com")
a.Click(telatest.ByRole("button", "Login"))
a.Expect(telatest.ByRole("switch", "Dark mode"), telatest.Checked(true))
```

The [gallery's own tests](https://github.com/kuronosu/tela/tree/main/examples/kit)
drive the sidebar with the keyboard alone and assert its aria snapshot.

## Known gaps

- **`Select`** always opens below (or above) its trigger, as shadcn's `position="popper"`; no scroll buttons.
- **`NumberInput`** has no format options (a currency, a percentage, a unit): write them in its label.
- **`Toaster`** has no swipe to dismiss, no promise helper (show a `Loading` toast and replace it) and no rich colors.
- **Dates**: no time of day and no typed date segments; `Calendar` has no year and month dropdowns, week numbers or multiple-date mode.
- **`Table`**: no column resizing or editing, and no selection of its own: `Selected` marks the rows you say (`aria-selected`), and you handle the clicks (`RowProps`). It is virtual only when `RowHeight` is set (fixed row height).
- There is no `tela add <component>` to copy a component's source into your project (shadcn's model); customize by recipes.
