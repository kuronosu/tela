package platform

import "strings"

// Strings are the texts a backend shows itself, in the app's language
// (platform contract v8, ADR-251): the layers above translate them and
// give the backend plain strings by ID with [Desktop.SetStrings]. Absent
// IDs are not translated: the backend keeps its own text. A text that
// takes the app's name has "{name}" in it, which the backend replaces.
type Strings map[string]string

// Get returns the text of id, or def when the app gave none (or an empty
// one).
func (s Strings) Get(id, def string) string {
	if t := s[id]; t != "" {
		return t
	}
	return def
}

// Named is Get with "{name}" replaced by name.
func (s Strings) Named(id, def, name string) string {
	return strings.ReplaceAll(s.Get(id, def), "{name}", name)
}

// The IDs of the texts backends read; core's label table (ARCHITECTURE
// section 5, tela.Labels) holds them all with their English defaults, and a
// test keeps the two in step.
const (
	// The buttons of a native message box (Win32, Cocoa).
	StringMessageOK     = "tela.messagebox.ok"
	StringMessageCancel = "tela.messagebox.cancel"
	StringMessageYes    = "tela.messagebox.yes"
	StringMessageNo     = "tela.messagebox.no"

	// The app menu and the standard items of the macOS menu bar. About,
	// Hide and Quit take the app's name.
	StringMenuAbout           = "tela.menu.about"
	StringMenuServices        = "tela.menu.services"
	StringMenuHide            = "tela.menu.hide"
	StringMenuHideOthers      = "tela.menu.hideOthers"
	StringMenuShowAll         = "tela.menu.showAll"
	StringMenuQuit            = "tela.menu.quit"
	StringMenuEdit            = "tela.menu.edit"
	StringMenuWindow          = "tela.menu.window"
	StringMenuHelp            = "tela.menu.help"
	StringMenuUndo            = "tela.menu.undo"
	StringMenuRedo            = "tela.menu.redo"
	StringMenuCut             = "tela.menu.cut"
	StringMenuCopy            = "tela.menu.copy"
	StringMenuPaste           = "tela.menu.paste"
	StringMenuSelectAll       = "tela.menu.selectAll"
	StringMenuMinimize        = "tela.menu.minimize"
	StringMenuZoom            = "tela.menu.zoom"
	StringMenuClose           = "tela.menu.close"
	StringMenuBringAllToFront = "tela.menu.bringAllToFront"

	// The label of the save panel's file type popup (Cocoa).
	StringPanelFormat = "tela.panel.format"

	// Why the app keeps the screen on, and why it holds a logout, where the
	// system shows it (KeepAwake, SetUnsaved).
	StringAwakeReason   = "tela.session.awake"
	StringUnsavedReason = "tela.session.unsaved"

	// What the screen reader of a phone has no words of its own for (contract
	// v36, ADR-399): states, and the action that opens a context menu.
	StringAccessMixed     = "tela.access.mixed"
	StringAccessExpanded  = "tela.access.expanded"
	StringAccessCollapsed = "tela.access.collapsed"
	StringAccessBusy      = "tela.access.busy"
	StringAccessRequired  = "tela.access.required"
	StringAccessInvalid   = "tela.access.invalid"
	StringAccessMenu      = "tela.access.menu"
)

// RoleNames are the roles that a backend says by name where the system has no
// words for them (AXRoleDescription, Cocoa), with their names in English, those
// of WebKit and Chromium. RoleString is the ID of the app's.
var RoleNames = map[string]string{
	"alert":         "alert",
	"alertdialog":   "alert dialog",
	"application":   "application",
	"article":       "article",
	"banner":        "banner",
	"complementary": "complementary",
	"contentinfo":   "content information",
	"definition":    "definition",
	"deletion":      "deletion",
	"dialog":        "dialog",
	"document":      "document",
	"figure":        "figure",
	"form":          "form",
	"heading":       "heading",
	"insertion":     "insertion",
	"log":           "log",
	"main":          "main",
	"marquee":       "marquee",
	"math":          "math",
	"navigation":    "navigation",
	"note":          "note",
	"region":        "region",
	"search":        "search",
	"separator":     "separator",
	"status":        "status",
	"switch":        "switch",
	"tab":           "tab",
	"tabpanel":      "tab panel",
	"term":          "term",
	"timer":         "timer",
	"tooltip":       "tooltip",
}

// RoleString returns the ID of the name of a role of RoleNames.
func RoleString(role string) string { return "tela.role." + role }

// StringIDs lists the constants above.
var StringIDs = []string{
	StringMessageOK, StringMessageCancel, StringMessageYes, StringMessageNo,
	StringMenuAbout, StringMenuServices, StringMenuHide, StringMenuHideOthers, StringMenuShowAll,
	StringMenuQuit, StringMenuEdit, StringMenuWindow, StringMenuHelp, StringMenuUndo, StringMenuRedo,
	StringMenuCut, StringMenuCopy, StringMenuPaste, StringMenuSelectAll, StringMenuMinimize,
	StringMenuZoom, StringMenuClose, StringMenuBringAllToFront, StringPanelFormat,
	StringAwakeReason, StringUnsavedReason,
	StringAccessMixed, StringAccessExpanded, StringAccessCollapsed, StringAccessBusy,
	StringAccessRequired, StringAccessInvalid, StringAccessMenu,
}
