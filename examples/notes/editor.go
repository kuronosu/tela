package main

import (
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/notes/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Editor is the third pane: a thin header with the folder, the tags and the
// state of the note, the title, the text, and a status line. Its fields are
// controlled: they show the note and report every edit. It is keyed by the
// note (see screen), so each note gets fields of its own, with their own
// caret and undo history.
type Editor struct {
	Book    notebook
	Files   files
	Locks   locks
	Note    Note
	Prefs   Prefs
	Folders []string
	Keys    keyring
	// View is how the note is shown: viewEdit, viewSplit (the text beside
	// its Markdown preview, when the editor is wide enough) or viewPreview;
	// OnView changes it.
	View   string
	OnView func(string)
}

// The views of the editor.
const (
	viewEdit    = "edit"
	viewSplit   = "split"
	viewPreview = "preview"
)

// splitWidth is how wide the editor must be to offer the split view.
const splitWidth = 720

func (e Editor) Build() tela.Node {
	n := e.Note
	pane := tela.UseElementRef()
	wide := tela.UseSize(pane).Get().Width >= splitWidth
	// A new note has the cursor in its title; the others, in their text.
	titleFirst := tela.UseOnce(func() bool { return n.Title == "" && n.Text == "" })
	view := e.View
	if view == viewSplit && !wide {
		view = viewEdit // the window got narrower
	}
	// The fields are the title and the text; the preview is the same note as
	// Markdown.
	fields := noteFields{Book: e.Book, Note: n, Prefs: e.Prefs, TitleFirst: titleFirst, Class: "px-8 pt-7"}
	var content tela.Child
	switch {
	case n.Hidden():
		content = lockedPane(e.Keys.Hint(), e.Keys.Busy, e.Keys.KeyGone, func() { e.Locks.toggleLock(n.ID) })
	case view == viewPreview:
		content = Div(Class("flex min-h-0 flex-1"), preview(n, e, "px-8"))
	case view == viewSplit:
		fields.Class = "ps-8 pe-6 pt-7"
		content = Div(Class("flex min-h-0 flex-1"), fields, preview(n, e, "border-s border-border ps-6 pe-8"))
	default:
		content = fields
	}
	return Div(Ref(pane), Class("flex min-w-0 flex-1 flex-col max-[45rem]:h-[32rem] max-[45rem]:flex-none"), e.bar(view, wide), content, noteFooter(n))
}

// bar is the row over the note: its folder and tags, and what can be done
// with it.
func (e Editor) bar(view string, wide bool) tela.Node {
	book, n := e.Book, e.Note
	// With large text it takes the rows it needs.
	return Div(Class("flex min-h-11 shrink-0 flex-wrap items-center gap-2 border-b border-border px-4 text-xs text-muted-foreground"),
		FolderMenu{Folder: n.Folder, Folders: e.Folders, OnFolder: func(name string) { book.setFolder(n.ID, name) }},
		Map(n.Tags(), func(t string) tela.Node {
			return Span(Key(t), Class("rounded-md bg-gold/10 px-1.5 py-0.5 font-medium text-gold"), Text("#"+t))
		}),
		Span(Class("ms-auto flex flex-wrap items-center justify-end gap-2"),
			If(n.Dirty(), Span(Class("flex items-center gap-1.5"),
				Span(Role("img"), AriaLabel("Unsaved changes"), Class("size-1.5 rounded-full bg-gold")), Text("Unsaved"))),
			If(!n.Hidden(), viewToggle(view, wide, e.OnView)),
			lockButton(n, e.Keys.Hint(), e.Keys.Busy, func() { e.Locks.toggleLock(n.ID) }),
			pinButton(n.Pinned, func() { book.togglePin(n.ID) }),
			If(!n.Hidden(), outputMenu{Locked: n.Locked, OnPrint: func() { e.Files.print(n.ID) }, OnExport: func() { e.Files.export(n.ID) }}),
			kit.Tooltip{
				Trigger: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: icons.Trash, AriaLabel: "Delete note",
					OnClick: book.deleteOpen, Class: "size-7 text-muted-foreground"},
				Text: "Delete note", Placement: "bottom",
			},
		),
	)
}

// noteFields is the title and the text of a note, to write in.
type noteFields struct {
	Book       notebook
	Note       Note
	Prefs      Prefs
	TitleFirst bool // the title gets the focus, not the text
	Class      string
}

func (f noteFields) Build() tela.Node {
	n, body := f.Note, tela.UseElementRef()
	wrap := ""
	if !f.Prefs.WordWrap {
		wrap = "text-nowrap overflow-x-auto"
	}
	return Div(Class("flex min-h-0 min-w-0 flex-1 flex-col", f.Class),
		Input(AriaLabel("Title"), Placeholder("Untitled"), AutoFocus(f.TitleFirst),
			Bind(n.Title, func(title string) { f.Book.setTitle(n.ID, title) }),
			OnKeyDown(func(k tela.KeyboardEvent) {
				if k.Key == "Enter" {
					k.PreventDefault()
					body.Focus()
				}
			}),
			Class("w-full bg-transparent text-[1.75rem] leading-9 font-semibold tracking-tight caret-gold outline-none placeholder:text-muted-foreground/50")),
		Textarea(Ref(body), AriaLabel("Note text"), Placeholder("Start typing…"), AutoFocus(!f.TitleFirst),
			Bind(n.Text, func(text string) { f.Book.setText(n.ID, text) }),
			Class("mt-4 min-h-0 w-full flex-1 resize-none bg-transparent pb-6 text-foreground/90 caret-gold outline-none",
				"selection:bg-gold/30 placeholder:text-muted-foreground/50",
				fontClass(f.Prefs.FontSize), spacingClass(f.Prefs.LineSpacing), wrap)),
	)
}

// noteFooter is where the note is kept, and how long it is.
func noteFooter(n Note) tela.Node {
	where := "In your library"
	switch {
	case n.Hidden():
		where = "Encrypted in your library"
	case n.Path != "":
		where = n.Path
	}
	return Div(Class("flex min-h-9 shrink-0 flex-wrap items-center justify-between gap-x-4 border-t border-border px-6 text-[0.6875rem] text-muted-foreground"),
		Span(Class("min-w-24 flex-1 truncate"), Text(where)),
		If(!n.Hidden(), Span(Class("shrink-0 tabular-nums"), Textf("%d words · %d characters", n.Words(), n.Characters()))),
	)
}

// preview is the note as Markdown (kit.Markdown): its title above its text.
// Checking a task edits the text, and a link to another note opens it
// (OnLink).
func preview(n Note, e Editor, class string) tela.Node {
	title := strings.TrimSpace(n.Title)
	var body tela.Node = kit.Markdown{Source: n.Text, OnLink: e.Book.openLink, Class: fontClass(e.Prefs.FontSize),
		OnToggleTask: func(i int, checked bool) { e.Book.setText(n.ID, toggleTask(n.Text, i, checked)) }}
	if strings.TrimSpace(n.Text) == "" {
		body = P(Class("text-muted-foreground/70"), Text("Nothing to preview yet."))
	}
	return Div(Role("region"), AriaLabel("Preview"), Class("min-h-0 min-w-0 flex-1 overflow-y-auto pt-7 pb-6", class),
		If(title != "", H1(Class("mb-4 text-[1.75rem] leading-9 font-semibold tracking-tight"), Text(title))),
		body,
	)
}

// viewToggle is the segmented control of the header: edit, the text beside
// its preview (when the editor has the room) and preview.
func viewToggle(view string, split bool, onView func(string)) tela.Node {
	items := []kit.ToggleGroupItem[string]{{Value: viewEdit, Icon: icons.Pencil, AriaLabel: "Edit"}}
	if split {
		items = append(items, kit.ToggleGroupItem[string]{Value: viewSplit, Icon: icons.Columns2, AriaLabel: "Side by side"})
	}
	items = append(items, kit.ToggleGroupItem[string]{Value: viewPreview, Icon: icons.Eye, AriaLabel: "Preview"})
	return kit.ToggleGroup[string]{AriaLabel: "View", Items: items, Size: kit.Sm, Value: &view, OnValueChange: onView, Class: "me-1",
		ItemClass: "h-7 min-w-7 px-1.5 text-muted-foreground aria-pressed:text-foreground checked:text-foreground"}
}

// lockButton is the icon button that locks the note: a lock that is open
// for a note that is not locked, and in the accent color for a locked one
// (named "Lock now" while it is unlocked, "Unlock note" while it is hidden).
// A hint takes the button out of use and says why in its tooltip.
func lockButton(n Note, hint string, busy bool, onClick func()) tela.Node {
	label, icon, class := "Lock note", icons.LockOpen, "text-muted-foreground"
	switch {
	case n.Hidden():
		label, icon, class = "Unlock note", icons.Lock, "text-gold"
	case n.Locked:
		label, icon, class = "Lock now", icons.Lock, "text-gold"
	}
	button := kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: icon, AriaLabel: label,
		Disabled: busy, OnClick: onClick, Class: "size-7 " + class}
	if hint != "" {
		// Disabled for assistive technologies but not inert, so that the
		// tooltip that says why still opens.
		button.Disabled, button.OnClick, button.Props = false, nil, AriaDisabled(true)
		button.Class += " opacity-50"
		label = hint
	}
	return kit.Tooltip{Trigger: button, Text: label, Placement: "bottom"}
}

// lockedPane takes the place of the fields of a locked note that is not
// unlocked. hint is why the note cannot be unlocked (no keyring), and
// keyGone says the keyring lost the key.
func lockedPane(hint string, busy, keyGone bool, onUnlock func()) tela.Node {
	desc := "Its title and text are encrypted in your library. Unlock it to read and edit; it locks again when you hide the window."
	button := "Unlock"
	switch {
	case hint != "":
		desc = hint
	case keyGone:
		desc = "The key for your locked notes is no longer in the system keyring, so this note cannot be opened. Its encrypted text is still in your library."
		button = "Try again"
	}
	if busy {
		button = "Unlocking…"
	}
	return Div(Class("flex min-h-0 flex-1 flex-col items-center justify-center gap-5 px-10 text-center"),
		Span(Class("flex size-12 items-center justify-center rounded-full bg-gold/10 text-gold"),
			Icon(icons.Lock, Class("size-5"), AriaHidden(true))),
		Div(Class("flex flex-col items-center gap-1.5"),
			H2(Class("text-lg font-semibold tracking-tight"), Text("This note is locked")),
			P(Class("max-w-sm text-[0.8125rem] leading-5 text-muted-foreground"), Text(desc)),
		),
		kit.Button{Icon: icons.LockOpen, Disabled: hint != "" || busy, OnClick: onUnlock, Text: button},
	)
}

// pinButton is the icon button that pins and unpins the note, pressed while
// it is pinned.
func pinButton(pinned bool, onClick func()) tela.Node {
	class := "text-muted-foreground"
	label := "Pin note"
	if pinned {
		class, label = "text-gold", "Unpin note"
	}
	return kit.Tooltip{
		Trigger: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: icons.Pin, AriaLabel: "Pin note",
			OnClick: onClick, Class: "size-7 " + class, Props: AriaPressed(pinned)},
		Text: label, Placement: "bottom",
	}
}

// folderKey names an entry of the folder menu: a folder (Name, "" for none),
// the radio group of the folders, or "New folder…".
type folderKey struct {
	Kind int
	Name string
}

const (
	keyFolder = iota
	keyFolderGroup
	keyNewFolder
)

// FolderMenu is the folder of the note in the editor's header, a button that
// opens a menu with the existing folders, "No folder" and "New folder…",
// which asks for a name in a dialog.
type FolderMenu struct {
	Folder   string
	Folders  []string
	OnFolder func(string)
}

func (m FolderMenu) Build() tela.Node {
	creating := tela.UseValue(false)
	chosen := folderKey{Kind: keyFolder, Name: m.Folder}
	radios := []kit.MenuItem[folderKey]{{Key: folderKey{Kind: keyFolder}, Label: "No folder"}}
	for _, f := range m.Folders {
		radios = append(radios, kit.MenuItem[folderKey]{Key: folderKey{Kind: keyFolder, Name: f}, Label: f})
	}
	label := m.Folder
	if label == "" {
		label = "No folder"
	}
	return Fragment(
		kit.DropdownMenu[folderKey]{
			Trigger: kit.Button{Variant: kit.Ghost, Size: kit.Sm, Icon: icons.Folder, IconEnd: icons.ChevronDown,
				AriaLabel: "Folder: " + label, Class: "h-7 gap-1.5 px-2 text-xs font-normal text-muted-foreground",
				Text: label},
			Align: "start",
			Items: []kit.MenuItem[folderKey]{
				{Kind: kit.MenuRadioGroup, Key: folderKey{Kind: keyFolderGroup}, Label: "Folder", Items: radios,
					Value: &chosen, OnValueChange: func(k folderKey) { m.OnFolder(k.Name) }},
				{Kind: kit.MenuSeparator},
				{Key: folderKey{Kind: keyNewFolder}, Label: "New folder…", Icon: icons.FolderPlus,
					OnSelect: func() { creating.Set(true) }},
			},
		},
		kit.Dialog{
			BindOpen:    creating,
			Title:       "New folder",
			Description: "The note moves into it.",
			Class:       "sm:max-w-sm",
			Children: newFolderForm{
				OnCreate: func(name string) {
					creating.Set(false)
					m.OnFolder(name)
				},
				OnCancel: func() { creating.Set(false) },
			},
		},
	)
}

// newFolderForm asks for the name of a folder. It exists only while the
// dialog is open, so the name starts empty each time.
type newFolderForm struct {
	OnCreate func(name string)
	OnCancel func()
}

func (f newFolderForm) Build() tela.Node {
	name, setName := tela.UseState("")
	valid := strings.TrimSpace(name) != ""
	return Form(Class("flex flex-col gap-4"),
		OnSubmit(func() {
			if valid {
				f.OnCreate(name)
			}
		}),
		kit.Input{AriaLabel: "Folder name", Placeholder: "Folder name", AutoFocus: true, Value: &name, OnValueChange: setName.Set},
		Div(Class("flex justify-end gap-2"),
			kit.Button{Variant: kit.Outline, Type: "button", OnClick: f.OnCancel, Text: "Cancel"},
			kit.Button{Type: "submit", Disabled: !valid, Text: "Create"},
		),
	)
}

// outputMenu is the printer button of the editor's header: a menu with
// Print… and Export as PDF…, which print.go does. A locked note that is
// unlocked can be printed but not exported, as it cannot be saved to a
// file.
type outputMenu struct {
	Locked            bool
	OnPrint, OnExport func()
}

func (m outputMenu) Build() tela.Node {
	mod := useCmdName()
	return kit.Tooltip{
		Trigger: kit.DropdownMenu[string]{
			Trigger: kit.Button{Variant: kit.Ghost, Size: kit.IconSm, Icon: icons.Printer, AriaLabel: "Print or export",
				Class: "size-7 text-muted-foreground"},
			Align: "end",
			Items: []kit.MenuItem[string]{
				{Key: "print", Label: "Print…", Icon: icons.Printer, Shortcut: mod + "+P", OnSelect: m.OnPrint},
				{Key: "export", Label: "Export as PDF…", Icon: icons.FileDown, Shortcut: mod + "+Shift+E", Disabled: m.Locked, OnSelect: m.OnExport},
			},
		},
		Text: "Print or export", Placement: "bottom",
	}
}
