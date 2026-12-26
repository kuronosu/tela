// Package kit provides styled components for Tela apps: a button, a card, a
// text field, in the look of shadcn/ui (style "new-york-v4", at the
// registry commit [ShadcnCommit]), built on the behavior hooks of package
// aria and the classes of package h. It is the layer an app is written
// with; reach for aria and h when a component of the kit does not fit.
//
// # The shape of a component
//
// Every component is a struct component: its props
// are the fields of the struct, and Build returns its element.
//
//	kit.Button{Variant: kit.Outline, Size: kit.Sm, OnClick: save, Text: "Save"}
//
// Every component has the same few fields, with the same meaning:
//
//   - Class is added to the classes of the root element after the
//     component's own, and Tela's class order is last-wins, so Class
//     overrides the look with no merging: Class: "w-full" widens a Card,
//     Class: "rounded-full" rounds a Button.
//   - Props is a tela.Child with more props for the root element, such as
//     h.Key, h.TestID or h.OnMouseEnter(...). It takes one value: merge
//     several with tela.MergeProps(h.TestID("save"), h.OnMouseEnter(warm)).
//   - Text is the label of a Button, Badge, Toggle, Label or Tooltip, and
//     Children (Content in a Tooltip) is the content as a tela.Component; in
//     those it is drawn in place of Text.
//   - A component with several parts has a tela.Component field for each
//     (kit.Card has Action, Children and Footer); nil leaves it out. A part
//     that is nearly always text is a string (Title, Description, a Field's
//     Label and Error), with a second field for a component in its place:
//     TitleContent, DescriptionContent. The Class of a part is named after
//     it: HeaderClass, FooterClass.
//   - Behavior fields are named after the HTML or React prop they stand for:
//     Disabled, OnClick, Type, Placeholder, Name, ID, ReadOnly, AutoFocus,
//     MaxLength. Variant and Size choose among the looks of the recipe.
//   - Icons are slots: every icon a component draws is a tela.Icon field
//     (Button.Icon and IconEnd, Badge.Icon), so an app uses the icon set it
//     likes, such as icons/lucide. Where shadcn draws an icon itself, the
//     field has Lucide's as its default (the X of Dialog.CloseIcon).
//
// A struct component compares its fields to skip a build, and one with a
// func field (OnClick, set or not) or a slice cannot be compared, so it
// builds on every parent build. That is cheap. When it matters, put it in a
// component of your own whose fields can be compared: a [tela.Callback] in
// place of the func.
//
// # Controlled and uncontrolled
//
// A component that has a value follows one rule, whatever the
// value is. Give a pointer to your state to control it, a default to leave
// it to the component, and a callback to be told of changes:
//
//	name, setName := tela.UseState("")
//	kit.Input{Value: &name, OnValueChange: setName.Set} // controlled
//	kit.Input{DefaultValue: "Ana"}                      // uncontrolled
//
// The same names recur: Value/DefaultValue/OnValueChange for a string, Checked
// (*bool)/DefaultChecked/OnCheckedChange for an on/off control, Open
// (*bool)/DefaultOpen/OnOpenChange for what opens and closes. A control that
// holds a choice among keys takes Value *K, DefaultValue *K and OnValueChange
// func(K).
//
// Bind is the value and its change in one field, a [tela.Binding]: a
// *tela.Value, or one field of the struct in a Value ([tela.Value.Field]).
// What opens and closes has BindOpen, and the checkbox item of a menu
// BindChecked:
//
//	open := tela.UseValue(false)
//	kit.Dialog{BindOpen: open, Title: "Welcome"}
//
// A DefaultValue is a pointer when the zero value of its type is a valid
// value, so that "no default" and "the zero value" differ: a choice among
// keys (the int 0 can be a tab), a slider (0 can be where it starts) and a
// color (the zero Color is transparent black) take new(...) of the value
// (kit.Tabs[int]{DefaultValue: new(0)}), and nil leaves the choice to the
// component. Where the zero value means "none" it stays a value: a string,
// an aria.Date, an aria.DateRange. So it does in a [NumberInput].
//
// # Customization, in three levels
//
// 1. Theme tokens. [Theme] is shadcn's neutral theme with a 10 px radius;
// change its colors and every component follows (bg-primary,
// text-muted-foreground and the other classes of the recipes are tokens):
//
//	theme := kit.Theme()
//	theme.Colors["primary"] = tela.SchemeColor{Light: tela.Hex("#4f46e5"), Dark: tela.Hex("#818cf8")}
//	tela.Main(kit.App(tela.App{Title: "Notes", Root: Notes{}, Theme: &theme}))
//
// [App] gives a window the theme, when it has none, and its background and
// text color.
//
// 2. Recipes. The whole look of a component is data: a [Style] has one
// struct of class strings per component (ButtonStyle, CardStyle...), with a
// Root for the root element and a field for each other part, variant and
// size. [DefaultStyle] returns a copy of the defaults to edit and
// [StyleProvider] applies the edited one to a subtree, as h.Scheme does for
// the color scheme:
//
//	s := kit.DefaultStyle()
//	s.Card.Root += " backdrop-blur-xl"
//	s.Button.Variants["glass"] = "bg-white/10 text-white hover:bg-white/20"
//	return kit.StyleProvider{Style: &s, Children: Dashboard{}}
//
// A Variant or Size is valid when the active recipe defines it, so "glass"
// above is a variant of every Button under the provider. One the recipe
// does not define panics in dev mode, naming the ones it does and the
// closest, and uses the default look otherwise. Components of your own read
// the active style with [UseStyle]. Build a style once and do not edit it
// after giving it to a provider.
//
// 3. Per instance. Class, the Class of a part, Props and the icon slots
// change one component:
//
//	kit.Card{Class: "w-full max-w-sm", HeaderClass: "pb-6 border-b", TitleLevel: 2, Title: "Billing"}
//
// # What is there
//
// Button, Badge, Alert, Card, Avatar, AvatarGroup, Label, Input, Textarea,
// NumberInput, FileInput, Separator, Skeleton, Field, FieldSet, Select, Tabs, Table
// and Toaster; the overlays Dialog, AlertDialog, Popover and Tooltip; the menus
// DropdownMenu, Menubar and ContextMenu; the controls that choose: Checkbox,
// Switch, RadioGroup, Toggle, ToggleGroup (the segmented control), Slider and
// Progress; the dates: Calendar, RangeCalendar, DatePicker and
// DateRangePicker; [Markdown] and [Video]; and the [TitleBar] and
// [WindowControls] of a frameless window (below). [UseForm] checks what the
// user writes in them. A [ColorPicker] chooses a [tela.Color] with an area for
// the saturation and brightness, a hue slider, an optional alpha slider, a hex
// field and optional swatches; a [ColorInput] is the same behind a button
// that shows the color (the look of both is the kit's own, shadcn/ui has
// no color picker):
//
//	kit.ColorPicker{Value: &color, OnValueChange: setColor.Set, Alpha: true,
//	    Swatches: []tela.Color{tela.Hex("#ef4444"), tela.Hex("#22c55e")}}
//	kit.ColorInput{DefaultValue: new(tela.Hex("#6366f1")), OnValueCommit: save}
//
// An [Alert] is a callout with an icon, a title and a description; the tones
// [Success], [Warning] and [Info] are variants of it and of [Badge], which
// also has a Dot; a [Button] with Loading shows a spinner, ignores presses and
// keeps its width; an [Input] takes an Icon and an IconEnd; a [Separator] a
// Caption; an [Avatar] a Name and a Color (AvatarAuto picks one from the
// name), and an [AvatarGroup] overlaps a row of them with a "+N":
//
//	kit.Alert{Variant: kit.Destructive, Icon: lucide.CircleAlert, Title: "Payment failed",
//	    Description: "Your card was declined."}
//	kit.Button{Type: "submit", Loading: saving, Text: "Save"}
//	kit.Input{Icon: lucide.Search, Placeholder: "Search...", Class: "max-w-sm"}
//	kit.AvatarGroup{Max: 3, Avatars: []kit.Avatar{{Name: "Mei Tanaka", Color: kit.AvatarAuto}, {Name: "Ada Lovelace", Color: kit.AvatarAuto}}}
//
// A [Table] shows rows of any type through columns, sorts
// by a header (aria-sort, Enter and Space) and keeps its header and leading
// columns in place when it scrolls:
//
//	kit.Table[Invoice]{Rows: invoices, RowKey: func(i Invoice) any { return i.ID },
//	    Columns: []kit.Column[Invoice]{
//	        {Header: "Invoice", Cell: func(i Invoice) tela.Node { return h.Text(i.ID) }, Sticky: true, Width: "120px",
//	            Sort: func(a, b Invoice) int { return strings.Compare(a.ID, b.ID) }},
//	        {Header: "Amount", Align: kit.AlignRight, Cell: showAmount, Sort: byAmount},
//	    }}
//
// A [Calendar] chooses a date and a [RangeCalendar] a span (the aria.Date and
// aria.DateRange of package aria, comparable days with no time or zone; the
// zero value is none), with limits (Min, Max, IsDateUnavailable), several
// months and the names, digits, first weekday and direction of the locale. A
// [DatePicker] and a [DateRangePicker] are shadcn's date picker: an outline
// button showing the date that opens a popover with the calendar and closes
// when the date, or the range, is chosen:
//
//	day, setDay := tela.UseState(aria.Date{})
//	kit.DatePicker{Value: &day, OnValueChange: setDay.Set, Min: aria.Today()}
//
// A [Field] is the usual way to put a label, a control, help text
// and an error together: it ties them with an id, so the label names the
// control and clicking it focuses the control, and the control is described
// by the error or the help text. Input, Textarea, NumberInput, FileInput, Select,
// DatePicker, DateRangePicker, ColorInput, Checkbox and Switch take the field's id; a
// ColorPicker gives it to its hex field.
//
//	kit.Field{Label: "Email", Description: "We never share it.", Error: errs.Email,
//	    Children: kit.Input{Type: "email", Value: &email, OnValueChange: setEmail.Set}}
//
// A Field's LabelEnd and DescriptionEnd are slots at the end of the label's
// line and the description's (a "Forgot password?" link, a counter), its
// LabelContent and DescriptionContent hold rich text, and a RadioGroup or a
// ToggleGroup inside it is named by its label.
//
// A horizontal Field puts the control first; ControlAfter puts it after the
// text, as in a row of switches. A [FieldSet] captions a group of controls
// with a legend and names a RadioGroup or ToggleGroup inside it:
//
//	kit.FieldSet{Legend: "Theme", Children: kit.RadioGroup[string]{Items: themes}}
//
// # Title bars
//
// A window that draws its own title bar (tela.Window and tela.App with
// Frameless, or a Wayland desktop without server-side decorations) uses a
// [TitleBar]: a drag area with a title, slots at the start, in the middle
// and at the end, and the [WindowControls] (minimize, maximize or restore,
// close) at the side of the platform, in the look of Windows, GNOME or
// macOS (a [Variant]: Windows, GNOME, MacOS; the platform's by default). The
// OS handles drag and double click; buttons and fields in the slots stay
// clickable. The bar dims while the window is not focused and drops its
// outline while it is maximized.
//
//	kit.TitleBar{
//	    Title:    "Notes",
//	    Leading:  kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Menu, AriaLabel: "Menu"},
//	    Trailing: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: lucide.Settings, AriaLabel: "Settings"},
//	}
//
// # Right to left
//
// The recipes of the kit are written with logical utilities (ps-*, pe-*,
// start-*, end-*, ms-*, me-*, rounded-s-*, rounded-e-*, text-start, text-end)
// and the rtl: variant, which are the physical ones in left-to-right and
// mirror under h.Dir("rtl"), so a kit page needs nothing but the direction
// to be mirrored: menu check marks and shortcuts, a select's items, a
// dialog's close button, a switch's thumb, a table's sticky columns, a
// progress bar's fill. What stays physical is a position that names a side
// (a Toaster's ToastBottomRight, a Popover's Placement "right"), as sonner's
// and Floating UI's do; an Align of "start" follows the direction.
//
// The components whose arrow keys or drag follow the direction (Slider,
// Tabs, ToggleGroup, RadioGroup, Menubar, ColorPicker, ColorInput and the
// calendars) read it at their position with tela.UseDirection, so an h.Dir
// around the app is all a right-to-left page needs: in it ArrowLeft goes to
// the next item and a slider's minimum is at the right.
//
//	f := i18n.UseFormatter()
//	return h.Div(h.Dir(f.Dir().String()), App{})
//
// Each of them also has a Direction field ("ltr" or "rtl"), which wins over
// the direction at its position and sets h.Dir on its root, for a component
// whose direction differs from its surroundings (a calendar has its Locale
// too).
//
// # Overlays and triggers
//
// A [Dialog], [AlertDialog], [Popover] and [Tooltip] draw in a Portal over
// the window, exist only while they are open (so what is inside them starts
// afresh each time) and enter and leave with a transition. Each has a
// Trigger slot, the element that opens it, BindOpen, and the Open (*bool),
// DefaultOpen and OnOpenChange of the controlled and uncontrolled rule.
//
//	kit.Dialog{
//	    Trigger:     kit.Button{Variant: kit.Outline, Text: "Edit profile"},
//	    Title:       "Edit profile",
//	    Description: "Make changes to your profile here.",
//	    Children:    form,
//	    Footer:      kit.Button{Text: "Save changes"},
//	}
//
// One rule makes every trigger slot of the kit work, Radix's asChild: the
// overlay needs to put props on the element that opens it (the press, the
// aria-expanded and aria-controls, the ref it is placed against, the hover
// of a tooltip), and it does not wrap the trigger in an element of its own.
// A trigger slot is a [Trigger], a component with one method,
// WithTriggerProps(tela.Prop) tela.Component, that merges the props into its
// root element. [Button] is a Trigger, as are the kit components that say
// so; a component of your own becomes one by adding the method; and any
// other element is made one with [TriggerFunc], which hands you the props to
// put where you like:
//
//	kit.Tooltip{
//	    Trigger: kit.TriggerFunc(func(p tela.Prop) tela.Node {
//	        return h.Button(p, h.Class("rounded-full"), h.Text("Docs"))
//	    }),
//	    Text: "Open the manual",
//	}
//
// A dialog is modal: the page is inert, Tab stays inside, Escape and a press
// on the scrim close it, and the focus returns to the trigger. An alert
// dialog is the same for a question that needs an answer, and is not
// closed by a press outside. A popover is not modal and closes when the
// focus or a press goes elsewhere. A tooltip opens on hover or keyboard
// focus and describes its trigger; the tooltips of a window are a group,
// so after one opened the next opens at once.
//
// A [Select] and a [Tabs] take their items as slices of structs, generic
// over the key type, and follow the value rule:
//
//	kit.Select[string]{Placeholder: "Select a fruit", Items: []kit.SelectItem[string]{
//	    {Value: "apple", Label: "Apple"}, {Value: "banana", Label: "Banana"}}}
//	kit.Tabs[string]{Tabs: []kit.Tab[string]{
//	    {Value: "account", Label: "Account", Content: AccountForm{}},
//	    {Value: "password", Label: "Password", Content: PasswordForm{}}}}
//
// Toasts have no component to place: a [Toaster] goes once around the app,
// and any component below it gets a handle with [UseToast] and shows toasts
// with it, from a handler or from any goroutine (the handle is comparable and
// every method is safe to call from any goroutine; there is no global):
//
//	tela.Main(kit.App(tela.App{Title: "Notes", Root: kit.Toaster{Children: Notes{}}}))
//
//	toast := kit.UseToast()
//	id := toast.Loading("Uploading…")
//	go func() { upload(); toast.Success("Uploaded", kit.ToastReplace(id)) }()
//
// # Menus
//
// A [DropdownMenu] (opens from a button), a [Menubar] (a row of menus) and
// a [ContextMenu] (opens on a right click inside an area) are built on the
// same model of items, [MenuItem], and draw the same panel. A menu is a
// slice of items of a kind: a plain item (a label, an icon, a shortcut that
// is only shown, a destructive variant, OnSelect), a checkbox item, a radio
// group, a label, a separator or a group; every item that can be chosen has
// a Key, and the menu's OnSelect reports the key of a plain item:
//
//	kit.DropdownMenu[string]{
//	    Trigger: kit.Button{Variant: kit.Outline, Text: "Account"},
//	    Align:   "start",
//	    Items: []kit.MenuItem[string]{
//	        {Kind: kit.MenuLabel, Label: "My account"},
//	        {Key: "profile", Label: "Profile", Shortcut: "⇧⌘P"},
//	        {Kind: kit.MenuCheckbox, Key: "bars", Label: "Status bar", DefaultChecked: true},
//	        {Kind: kit.MenuSeparator},
//	        {Key: "logout", Label: "Log out", Variant: kit.Destructive},
//	    },
//	    OnSelect: func(key string) { run(key) },
//	}
//
// The checkbox items and radio groups follow the value rule (Checked and
// OnCheckedChange, Value and OnValueChange, or a default), and an
// uncontrolled state is kept by the component, so it outlives the menu
// closing. Choosing an item closes the menu, as Radix's does, unless the
// item has KeepOpen. A MenuSub item opens a submenu, and a plain item with
// a Role (desktop.RoleCopy...) is one of the standard items.
//
// # The look
//
// The class strings are shadcn/ui's own, from the pinned commit
// [ShadcnCommit], with the translations Tela needs: data-[state=...]: is
// checked: or an aria-*: variant, [&_svg]: classes are on the icon slot, a
// has-[>svg]: padding is a Go condition, and a border with no color (shadcn
// sets the border color of every element in its base layer) is
// border-border. The components are compared with shadcn's markup rendered
// by Chromium with Tailwind; the color picker has no shadcn original.
package kit
