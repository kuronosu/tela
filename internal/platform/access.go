package platform

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/kuronosu/tela/internal/platform/internal/idmap"
)

// Accessibility (platform contract v5, ADR-246). See "Accessibility" in
// the package documentation for the model; this file holds its types.
//
// The tree is flat data: package platform sits below package semantics,
// so it cannot use semantics.Node, and the bridges keep copies of it on
// other threads, so it holds no pointers into the layers above. Every
// node is an AccessNode value naming its children by AccessID.

// AccessID identifies a node of a window's accessibility tree. It is
// never 0 for a node (0 means none in the fields that refer to one) and
// stays the same for the life of the element the node stands for, across
// updates, so a bridge keeps its objects by ID.
type AccessID uint64

// AccessKind is the kind of an [AccessNode].
type AccessKind uint8

const (
	// AccessElement is an element; Role says what it is.
	AccessElement AccessKind = iota
	// AccessRoot is the root of the tree: the window's content. It has
	// no Role; bridges expose it as the window (AT-SPI frame, the UIA
	// fragment root, the window's content view).
	AccessRoot
	// AccessText is a run of text, Text, inside its parent element: the
	// text a bridge's text interface reads (AT-SPI Text, UIA TextPattern,
	// AXValue of static text).
	AccessText

	accessKindCount
)

var accessKindNames = [...]string{"element", "root", "text"}

func (k AccessKind) String() string {
	if k < accessKindCount {
		return accessKindNames[k]
	}
	return fmt.Sprintf("AccessKind(%d)", uint8(k))
}

// AccessToggle is a tri-state ARIA value (aria-checked, -pressed,
// -selected, -expanded): not set, false, true or mixed. Its values are
// those of semantics.Toggle.
type AccessToggle uint8

const (
	ToggleUnset AccessToggle = iota
	ToggleFalse
	ToggleTrue
	ToggleMixed
)

var accessToggleNames = [...]string{"unset", "false", "true", "mixed"}

func (t AccessToggle) String() string {
	if int(t) < len(accessToggleNames) {
		return accessToggleNames[t]
	}
	return fmt.Sprintf("AccessToggle(%d)", uint8(t))
}

// AccessStates is a set of boolean states of an [AccessNode].
type AccessStates uint32

const (
	// AccessFocused: the element has the keyboard focus of the window
	// (also while the window itself is not focused); AccessUpdate.Focus
	// names it.
	AccessFocused AccessStates = 1 << iota
	// AccessFocusable: the element can take the focus now.
	AccessFocusable
	// AccessDisabled: the element is disabled (Disabled, AriaDisabled).
	AccessDisabled
	// AccessScrollable: a scroll container the user can scroll whose
	// content overflows.
	AccessScrollable
	// AccessMultiline: a text field that takes several lines (Textarea).
	AccessMultiline
	// AccessReadOnly: a text field the user cannot edit, or AriaReadOnly.
	AccessReadOnly
	// AccessRequired: AriaRequired.
	AccessRequired
	// AccessBusy: AriaBusy: the element is being updated; a live region
	// that is busy announces nothing until it is not.
	AccessBusy
	// AccessInvalid: the element's value fails validation (AriaInvalid,
	// or a text field's own validity).
	AccessInvalid
	// AccessProtected: a password field. Value holds the masked text (one
	// bullet per grapheme cluster); bridges expose it as a password field
	// (AT-SPI password text, UIA IsPassword, AXSecureTextField).
	AccessProtected
	// AccessModal: AriaModal, a modal dialog.
	AccessModal
	// AccessMultiSelectable: AriaMultiSelectable.
	AccessMultiSelectable
	// AccessAtomic: a live region (Live set) whose whole text is read on a
	// change (aria-atomic; implicit for alert and status).
	AccessAtomic
	// AccessInline: the node is laid out inline (a text, a Span in a
	// paragraph): its text runs on with its neighbors'. Between nodes
	// that are not inline, text consumers put a word break.
	AccessInline

	accessStateEnd
)

var accessStateNames = [...]string{"focused", "focusable", "disabled", "scrollable", "multiline", "readonly",
	"required", "busy", "invalid", "protected", "modal", "multiselectable", "atomic", "inline"}

func (s AccessStates) String() string {
	var b strings.Builder
	for i, name := range accessStateNames {
		if s&(1<<i) != 0 {
			if b.Len() > 0 {
				b.WriteByte('|')
			}
			b.WriteString(name)
		}
	}
	if rest := s &^ (accessStateEnd - 1); rest != 0 {
		if b.Len() > 0 {
			b.WriteByte('|')
		}
		fmt.Fprintf(&b, "%#x", uint32(rest))
	}
	return b.String()
}

// AccessAction is an action an assistive technology (AT) asks a node to
// perform ([AccessActionEvent]); a node lists the ones it supports in
// AccessNode.Actions.
type AccessAction uint8

const (
	// AccessActionDefault is the default action, a click: HTML's
	// element.click() (AT-SPI's "click", UIA Invoke and Toggle, AXPress).
	AccessActionDefault AccessAction = iota + 1
	// AccessActionFocus moves the keyboard focus to the node.
	AccessActionFocus
	// AccessActionSetValue replaces the value of a text field with
	// AccessActionEvent.Value (UIA ValuePattern.SetValue, AT-SPI
	// EditableText.SetTextContents, setting AXValue).
	AccessActionSetValue
	// AccessActionIncrement and AccessActionDecrement step a range widget
	// (slider, spinbutton, scrollbar) by one key press.
	AccessActionIncrement
	AccessActionDecrement
	// AccessActionExpand and AccessActionCollapse expand or collapse an
	// element with Expanded set.
	AccessActionExpand
	AccessActionCollapse
	// AccessActionScrollIntoView scrolls the containers around the node so
	// that it is visible.
	AccessActionScrollIntoView
	// AccessActionScrollBy scrolls a scroll container (AccessScrollable)
	// by AccessActionEvent.DX and DY logical pixels.
	AccessActionScrollBy
	// AccessActionSetSelection sets the caret and selection of a text
	// field to AccessActionEvent.Selection. The root lists it for the text
	// outside fields, whose selection (AccessUpdate.Selection) becomes
	// AccessActionEvent.Range (contract v33, ADR-446).
	AccessActionSetSelection
	// AccessActionShowMenu opens the context menu of the node, as the
	// ContextMenu key does (AXShowMenu, AT-SPI's "show-context-menu").
	AccessActionShowMenu
	// AccessActionSetNumber sets a range widget (slider, spinbutton,
	// scrollbar, the separator of a splitter) to
	// AccessActionEvent.Number, which the app keeps in the widget's range
	// and rounds to its step (contract v23, ADR-376): AT-SPI's Value
	// CurrentValue, UIA's RangeValuePattern.SetValue, setting AXValue. A
	// range widget that lists only increment and decrement takes steps
	// alone, as an ARIA widget does in a browser: the bridge steps it
	// toward the number.
	AccessActionSetNumber

	// AccessActionCut, AccessActionCopy, AccessActionPaste,
	// AccessActionDelete and AccessActionSelectAll do in a text field what
	// their keys do (contract v24, ADR-387), on
	// AccessActionEvent.Selection when HasSelection is set, else on the
	// field's own selection: AT-SPI's EditableText (CutText, CopyText and
	// DeleteText of a range, PasteText at an offset, a collapsed Selection).
	// A read-only field lists copy and select all alone, a password neither
	// cut nor copy. The root lists AccessActionCopy, of the text selected
	// outside fields (AccessUpdate.Selection). The clipboard is written, or
	// read, later on the UI thread.
	//
	// AccessActionSelectAll is also on a container whose items can all be
	// selected (AT-SPI's Selection.SelectAll).
	AccessActionCut
	AccessActionCopy
	AccessActionPaste
	AccessActionDelete
	AccessActionSelectAll
	// AccessActionSelect selects an item (Selected set) and no other,
	// without opening it nor moving the focus (contract v24, ADR-387): UIA's
	// SelectionItem.Select, AT-SPI's Selection.SelectChild where one item
	// can be selected. AccessActionAddToSelection (listed where several can
	// be, as AT-SPI's SelectChild there) and AccessActionRemoveFromSelection
	// (AT-SPI's DeselectChild) leave the other items as they are. An item
	// that lists none of them, such as a tab, a radio button, the option of
	// a select or one of the app's own, is selected by
	// AccessActionDefault; a client that asks to select the item that already
	// is gets no action then, since a click may undo it.
	AccessActionSelect
	AccessActionAddToSelection
	AccessActionRemoveFromSelection
	// AccessActionClearSelection leaves no item of a container selected
	// (AT-SPI's Selection.ClearSelection). A container of items with
	// AccessActionSelect that does not list it needs one selected (UIA's
	// IsSelectionRequired).
	AccessActionClearSelection

	accessActionEnd
)

var accessActionNames = [...]string{"", "default", "focus", "set-value", "increment", "decrement",
	"expand", "collapse", "scroll-into-view", "scroll-by", "set-selection", "show-menu", "set-number",
	"cut", "copy", "paste", "delete", "select-all",
	"select", "add-to-selection", "remove-from-selection", "clear-selection"}

// Valid reports whether a is one of the AccessAction constants.
func (a AccessAction) Valid() bool { return a > 0 && a < accessActionEnd }

func (a AccessAction) String() string {
	if a.Valid() {
		return accessActionNames[a]
	}
	return fmt.Sprintf("AccessAction(%d)", uint8(a))
}

// AccessActions is the set of actions a node supports: bit 1<<a for each
// AccessAction a.
type AccessActions uint32

// AccessActionsOf returns the set of actions as.
func AccessActionsOf(as ...AccessAction) AccessActions {
	var s AccessActions
	for _, a := range as {
		s |= 1 << a
	}
	return s
}

// Has reports whether the set holds action a.
func (s AccessActions) Has(a AccessAction) bool { return a.Valid() && s&(1<<a) != 0 }

func (s AccessActions) String() string {
	var b strings.Builder
	for a := AccessActionDefault; a < accessActionEnd; a++ {
		if s.Has(a) {
			if b.Len() > 0 {
				b.WriteByte('|')
			}
			b.WriteString(a.String())
		}
	}
	return b.String()
}

// AccessRange holds the numeric values of a range widget (slider,
// progressbar, spinbutton, scrollbar, meter): aria-valuenow, -valuemin and
// -valuemax, each with whether it is set.
type AccessRange struct {
	Now, Min, Max          float64
	HasNow, HasMin, HasMax bool
}

// AccessSelection is the caret and selection of a text field, as offsets
// in Unicode code points into the node's Value (not bytes: bridges
// convert to their platform's unit, UTF-16 for UI Automation and
// NSAccessibility, code points for AT-SPI). Anchor is where the selection
// started and Focus the caret: equal for a collapsed caret, Focus < Anchor
// for a backward selection.
type AccessSelection struct {
	Anchor, Focus int
}

// AccessScroll is how far a scroll container is scrolled and how much there
// is (contract v24, ADR-387), in logical pixels: the box the content shows
// through, ViewW by ViewH, is at X, Y of the content, which is ContentW by
// ContentH. X counts from the left edge of the content and Y from its top,
// in a right-to-left container too. In an axis the user cannot scroll the
// content is as large as the view and the offset 0.
//
//   - UIA's ScrollPattern: HorizontallyScrollable and VerticallyScrollable
//     (Scrolls), the scroll percents (Percent) and the view sizes
//     (ViewPercent). SetScrollPercent is an AccessActionScrollBy of the
//     difference (By).
//   - AT-SPI and NSAccessibility have no offset of a container: a scroll
//     bar's value is Percent()/100, and AXVisibleChildren are the children
//     that show ([AccessTree.Place]).
type AccessScroll struct {
	X, Y               float32
	ViewW, ViewH       float32
	ContentW, ContentH float32
}

// Scrolls reports whether the content is larger than the view in each axis.
func (s AccessScroll) Scrolls() (x, y bool) { return s.ContentW > s.ViewW, s.ContentH > s.ViewH }

// Percent returns the offsets from 0 to 100, -1 in an axis that does not
// scroll (UIA_ScrollPatternNoScroll).
func (s AccessScroll) Percent() (x, y float64) {
	p := func(at, view, content float32) float64 {
		if content <= view {
			return -1
		}
		return min(max(100*float64(at)/float64(content-view), 0), 100)
	}
	return p(s.X, s.ViewW, s.ContentW), p(s.Y, s.ViewH, s.ContentH)
}

// Max returns the farthest offsets, 0 in an axis that does not scroll.
func (s AccessScroll) Max() (x, y float32) {
	return max(s.ContentW-s.ViewW, 0), max(s.ContentH-s.ViewH, 0)
}

// ViewPercent returns how much of the content shows in each axis, up to 100.
func (s AccessScroll) ViewPercent() (x, y float64) {
	p := func(view, content float32) float64 {
		if content <= view {
			return 100
		}
		return 100 * float64(view) / float64(content)
	}
	return p(s.ViewW, s.ContentW), p(s.ViewH, s.ContentH)
}

// By returns the DX and DY of the AccessActionScrollBy that scrolls to the
// percents x and y; a negative one (UIA_ScrollPatternNoScroll), or that of an
// axis that does not scroll, leaves its axis where it is.
func (s AccessScroll) By(x, y float64) (dx, dy float32) {
	d := func(p float64, at, view, content float32) float32 {
		if !(p >= 0) || content <= view {
			return 0
		}
		return float32(min(p, 100)/100*float64(content-view)) - at
	}
	return d(x, s.X, s.ViewW, s.ContentW), d(y, s.Y, s.ViewH, s.ContentH)
}

// AccessNode is one node of a window's accessibility tree, flat data
// derived from semantics.Node (internal/semantics documents each value).
// Strings are empty and numbers 0 when unset.
type AccessNode struct {
	ID   AccessID
	Kind AccessKind
	// Role is the ARIA role of an element ("button", "heading",
	// "textbox"...): explicit or implicit after HTML-AAM; "generic" for
	// containers without one, "none" or "presentation" for elements
	// that are not exposed (see [AccessNode.Ignored]). Empty for the root
	// and texts. Bridges map it after W3C Core-AAM.
	Role string
	// Name and Description are the accessible name (W3C AccName) and
	// description, white space collapsed.
	Name, Description string
	// Value is the value of a text field (masked for AccessProtected) or
	// of a range widget (aria-valuetext, else aria-valuenow).
	Value string
	// Text is the text of an AccessText node, as written.
	Text string
	// URL is the destination of a link.
	URL string
	// Placeholder is the placeholder of a text field.
	Placeholder string
	// KeyShortcuts is aria-keyshortcuts ("Control+S Meta+S").
	KeyShortcuts string
	// AutomationID is the ID that the app gave the element ("save"), for the
	// tests of another program, the same in every run (contract v29, ADR-412):
	// UIA's AutomationId, NSAccessibility's AXIdentifier, and AT-SPI's
	// AccessibleId and object attribute "id".
	AutomationID string
	// Language is the language of the node and of what is below it, a BCP
	// 47 tag ("es", "zh-Hant"), where it differs from its parent's; on the
	// root, that of the window's texts, "" when nobody said it (contract
	// v23, ADR-376). [AccessTree.Language] gives the language of any node,
	// through the parents a bridge leaves out too: AT-SPI's Locale
	// property (a POSIX locale: es_CO) and the text attribute "language",
	// UIA's UIA_CulturePropertyId and UIA_CultureAttributeId (an LCID),
	// NSAccessibility's AXLanguage, an attribute of any element, and
	// NSAccessibilityLanguageTextAttribute of attributed strings (the tag).
	Language string
	// Range holds a range widget's values.
	Range AccessRange
	// States, toggles and the supported actions.
	States                               AccessStates
	Checked, Pressed, Selected, Expanded AccessToggle
	Actions                              AccessActions
	// Level is the heading level or aria-level.
	Level int
	// PosInSet and SetSize are an item's position (from 1) in its set and
	// the set's size (-1: unknown); 0 outside a set.
	PosInSet, SetSize int
	// RowCount is aria-rowcount of a table or grid (-1: unknown) and
	// RowIndex aria-rowindex of a row, or of a cell (from 1). ColCount and
	// ColIndex are the same of the columns, and RowSpan and ColSpan how many
	// rows and columns a cell covers (contract v24, ADR-387). They are what
	// the app said, 0 when it said nothing: [AccessTree.Table] has where
	// each cell is.
	RowCount, RowIndex                   int
	ColCount, ColIndex, RowSpan, ColSpan int
	// Sort is aria-sort of a header ("ascending", "descending", "other")
	// and Current aria-current ("page", "step", "location", "date",
	// "time", "true").
	Sort, Current string
	// HasPopup is aria-haspopup ("menu", "listbox", "tree", "grid",
	// "dialog"), Orientation aria-orientation ("horizontal", "vertical"),
	// AutoComplete aria-autocomplete ("inline", "list", "both").
	HasPopup, Orientation, AutoComplete string
	// Live is the politeness of a live region's root: "polite" or
	// "assertive" (explicit, or implied by the roles alert, status and
	// log); "" for every other node. AccessAtomic goes with it. LiveRoot
	// is the ID of the live region the node is in (its own for a region's
	// root), 0 outside every region. Core computes the announcements
	// (AccessUpdate.Announcements); bridges that also report regions to
	// the AT (AT-SPI's container-live attributes) read these.
	Live     string
	LiveRoot AccessID
	// Controls and ActiveDescendant are aria-controls and
	// aria-activedescendant: the IDs of the referenced nodes (0 for none).
	// The node may be missing from the tree (hidden).
	Controls, ActiveDescendant AccessID
	// LabelledBy, DescribedBy and ErrorMessage are the nodes Name,
	// Description and the message of an AccessInvalid element come from
	// (contract v23, ADR-376): the elements aria-labelledby names, else the
	// labels of a control that names itself with neither it nor aria-label;
	// the one aria-describedby names; the one aria-errormessage names. As
	// with Controls, 0 (or none) is no relation, and a node may be missing
	// from the tree: a bridge gives the AT the nodes its tree exposes.
	//
	//   - AT-SPI: the relations labelled-by, described-by and
	//     error-message, and their reverses label-for, description-for and
	//     error-for on the nodes named.
	//   - UIA: LabeledBy (one element: the first), DescribedBy (an array:
	//     both the description and the error message, as Core-AAM says).
	//   - NSAccessibility: AXTitleUIElement for a single label, else AXTitle
	//     with the name; AXErrorMessageElements; AXDescribedBy, with the
	//     description's text in AXHelp or AXCustomContent.
	LabelledBy                []AccessID
	DescribedBy, ErrorMessage AccessID
	// Selection is the caret and selection of a text field when
	// HasSelection is set.
	Selection    AccessSelection
	HasSelection bool
	// Layout is where the lines and the characters of the node's Text, or
	// of a field's Value (HasSelection), are; nil for any other node and
	// for a text that is not laid out: a bridge then has the newlines of
	// the text and Bounds.
	Layout *AccessTextLayout
	// Style is how that text is written, nil when Layout is.
	Style *AccessTextStyle
	// Key is what tells the element from its siblings in the app's code, the
	// same in every run, in the builds of tela dev; empty in the others
	// (contract v24, ADR-387). The host of tela dev finds the nodes of a
	// build in the tree of the last one with it; bridges do not use it.
	Key string
	// Scroll is where an AccessScrollable node is scrolled to, zero for any
	// other. Origin has where that puts its content.
	Scroll AccessScroll
	// Bounds is the node's rectangle in logical pixels, with transforms
	// applied: the bounding box of what it shows. It is measured from the
	// Origin of the node Scroller, or from the top left of the window's
	// content area when Scroller is 0; [AccessTree.Bounds] has it in the
	// window, where it may lie outside (scrolled away). So a scroll changes
	// the scroll container alone (contract v31, ADR-417).
	Bounds Rect
	// Scroller is the nearest scroll container whose content the node moves
	// with, an ancestor of it; 0 for one that no scroll moves, as a fixed
	// element, or that is not laid out. It is not always the nearest scroll
	// container around the node: an absolutely positioned one may escape it.
	Scroller AccessID
	// Origin is where the content of a scroll container starts, measured as
	// its Bounds; it moves with the content, against Scroll. Zero for a node
	// that is not the Scroller of any.
	Origin Point
	// Children are the node's children in order.
	Children []AccessID
}

// Has reports whether all of the states s are set.
func (n *AccessNode) Has(s AccessStates) bool { return n.States&s == s }

// Ignored reports whether n is a node most bridges leave out of the tree
// they expose, making its children their parent's (AccessKit's common
// filter, as Chromium ignores layout-only divs): an element with the role
// "none" or "presentation", or a "generic" container that is neither
// focusable, scrollable, clickable nor a live region and has no name or
// description. The root and texts are never ignored. Core sends these
// nodes anyway, so IDs and bounds stay available and every bridge
// decides with the same rule.
func (n *AccessNode) Ignored() bool {
	if n.Kind != AccessElement {
		return false
	}
	switch n.Role {
	case "none", "presentation":
		return true
	case "generic":
		return n.States&(AccessFocusable|AccessFocused|AccessScrollable) == 0 && !n.Actions.Has(AccessActionDefault) &&
			n.Live == "" && n.Name == "" && n.Description == ""
	}
	return false
}

// Equal reports whether n and o hold the same values, children included.
// Core sends a node again only when it is not Equal to the one it sent.
func (n *AccessNode) Equal(o *AccessNode) bool {
	return n.ID == o.ID && n.Kind == o.Kind && n.Role == o.Role &&
		n.Name == o.Name && n.Description == o.Description && n.Value == o.Value &&
		n.Text == o.Text && n.URL == o.URL && n.Placeholder == o.Placeholder &&
		n.KeyShortcuts == o.KeyShortcuts && n.AutomationID == o.AutomationID &&
		n.Language == o.Language && n.Range == o.Range && n.States == o.States &&
		n.Checked == o.Checked && n.Pressed == o.Pressed && n.Selected == o.Selected &&
		n.Expanded == o.Expanded && n.Actions == o.Actions && n.Level == o.Level &&
		n.PosInSet == o.PosInSet && n.SetSize == o.SetSize &&
		n.RowCount == o.RowCount && n.RowIndex == o.RowIndex &&
		n.ColCount == o.ColCount && n.ColIndex == o.ColIndex && n.RowSpan == o.RowSpan && n.ColSpan == o.ColSpan &&
		n.Sort == o.Sort && n.Current == o.Current && n.HasPopup == o.HasPopup &&
		n.Orientation == o.Orientation && n.AutoComplete == o.AutoComplete &&
		n.Live == o.Live && n.LiveRoot == o.LiveRoot &&
		n.Controls == o.Controls && n.ActiveDescendant == o.ActiveDescendant &&
		n.DescribedBy == o.DescribedBy && n.ErrorMessage == o.ErrorMessage && slices.Equal(n.LabelledBy, o.LabelledBy) &&
		n.Selection == o.Selection && n.HasSelection == o.HasSelection &&
		n.Key == o.Key && n.Scroll == o.Scroll && n.Bounds == o.Bounds &&
		n.Scroller == o.Scroller && n.Origin == o.Origin && slices.Equal(n.Children, o.Children) &&
		(n.Style == o.Style || n.Style != nil && o.Style != nil && *n.Style == *o.Style) && n.Layout.Equal(o.Layout)
}

// Rolled reports whether n is o but for where its content is scrolled to: the
// Origin, and the X and the Y of Scroll.
func (n *AccessNode) Rolled(o *AccessNode) bool {
	was := *o
	was.Scroll.X, was.Scroll.Y, was.Origin = n.Scroll.X, n.Scroll.Y, n.Origin
	return was.Equal(n)
}

// Strings returns the fields of n that are strings, for what is done to each of
// them. The remote protocol sends them in this order.
func (n *AccessNode) Strings() [17]*string {
	return [...]*string{&n.Role, &n.Name, &n.Description, &n.Value, &n.Text, &n.URL, &n.Placeholder, &n.KeyShortcuts,
		&n.Sort, &n.Current, &n.HasPopup, &n.Orientation, &n.AutoComplete, &n.Live, &n.Language, &n.Key, &n.AutomationID}
}

// Clone returns a copy of n that shares nothing with it but what never
// changes (Layout, Style).
func (n AccessNode) Clone() AccessNode {
	n.Children, n.LabelledBy = slices.Clone(n.Children), slices.Clone(n.LabelledBy)
	return n
}

// Announcement is a message for the user's assistive technology to speak
// without moving the focus: the change of a live region's content.
// Assertive interrupts what the AT is saying (aria-live="assertive",
// role alert); otherwise it waits (polite).
type Announcement struct {
	Text      string
	Assertive bool
}

// AccessUpdate is one change of a window's accessibility tree, given to
// [Window.SetAccessibility].
//
// # What changed in a node
//
// A node comes whole, and nothing says which of its fields changed: the
// bridge compares it with the node of the same ID in the tree before the
// update, which [AccessTree.Apply] leaves as it was. A node that the update
// did not name keeps its *AccessNode, and its fields. A client caches the
// attributes it reads, so a bridge tells it of each one that changed, also
// when it is the only one:
//
//   - Value and Range: aria-valuetext may change while Range.Now stays, and
//     the other way around.
//   - PosInSet, SetSize and Level: an item that comes or goes sends the
//     others of its set, numbered again.
//   - AutomationID, Sort, Current, KeyShortcuts, HasPopup, Orientation,
//     AutoComplete, Placeholder, URL, Live and LiveRoot, Language.
//   - RowCount, RowIndex, ColCount, ColIndex, RowSpan and ColSpan.
//   - Role, Name, Description, States, Checked, Pressed, Selected, Expanded and
//     Actions; LabelledBy, DescribedBy, ErrorMessage, Controls and
//     ActiveDescendant; Selection, Layout, Style, Scroll, Bounds, Scroller and
//     Origin.
//
// AT-SPI has a signal for some of them (PropertyChange, StateChanged) and
// object:attributes-changed for the rest, which clears the cache of libatspi;
// UIA raises the property's changed event, or AriaProperties'.
//
// What a node says of others changes without them in the update: the language
// of what is below it ([AccessTree.Language]), the places of the cells of its
// table ([AccessTree.Table]) and the reverse of its relations (what it labels,
// describes or explains), and where what a scroll container holds is in the
// window ([AccessTree.Bounds]), which a new Origin moves.
type AccessUpdate struct {
	// Nodes are the nodes that are new or changed since the previous
	// update, in no required order (core sends them parents first). The
	// first update after the bridge became active holds every node of the
	// tree. A node that is no longer reachable from Root through Children
	// is gone, with the nodes only it reached; an ID that comes back later
	// is a new node.
	Nodes []AccessNode
	// Root is the ID of the tree's root (an AccessRoot node).
	Root AccessID
	// Focus is the node that has the window's keyboard focus, Root when no
	// element has it. Bridges report focus changes to the AT when it
	// differs from the previous update's.
	Focus AccessID
	// Selection is the text selected outside the fields, whole in every
	// update, as Focus is (contract v23, ADR-376); [AccessTree.SelectedRange]
	// gives the part of each node.
	Selection AccessTextRange
	// Announcements are the live region changes to speak, in order.
	Announcements []Announcement
}

// Clone returns a copy of u that shares nothing with it.
func (u AccessUpdate) Clone() AccessUpdate {
	if u.Nodes != nil {
		nodes := make([]AccessNode, len(u.Nodes))
		for i := range u.Nodes {
			nodes[i] = u.Nodes[i].Clone()
		}
		u.Nodes = nodes
	}
	u.Announcements = slices.Clone(u.Announcements)
	return u
}

// CheckAccessUpdate panics with an actionable message if u is not a valid
// update: Root or Focus 0, a node with ID 0 or listed twice, an unknown
// kind or toggle, a kind and Role that do not go together, a child or label
// ID of 0, a text selection with one end, a string that is not valid UTF-8, a
// node that is its own Scroller, or bounds that are not finite or have a
// negative size. It checks u alone; whether its children are known depends on
// the updates before it ([AccessTree.Apply] checks that).
// Every backend calls it at the top of SetAccessibility.
func CheckAccessUpdate(u *AccessUpdate) {
	if u.Root == 0 {
		panicf("platform: SetAccessibility: AccessUpdate.Root is 0; it must name the root node")
	}
	if u.Focus == 0 {
		panicf("platform: SetAccessibility: AccessUpdate.Focus is 0; it is the Root when no element has the focus")
	}
	seen := make(map[AccessID]struct{}, len(u.Nodes))
	for i := range u.Nodes {
		n := &u.Nodes[i]
		if n.ID == 0 {
			panicf("platform: SetAccessibility: node %d of the update has ID 0", i)
		}
		if _, dup := seen[n.ID]; dup {
			panicf("platform: SetAccessibility: node %d is listed twice in one update", n.ID)
		}
		seen[n.ID] = struct{}{}
		if n.Kind >= accessKindCount {
			panicf("platform: SetAccessibility: node %d has the unknown kind %d", n.ID, n.Kind)
		}
		if (n.Kind == AccessElement) != (n.Role != "") {
			panicf("platform: SetAccessibility: node %d is a %v with the role %q; elements have a role, the root and texts none", n.ID, n.Kind, n.Role)
		}
		if n.Kind == AccessRoot && n.ID != u.Root {
			panicf("platform: SetAccessibility: node %d is a root but Root is %d", n.ID, u.Root)
		}
		if n.Kind == AccessText && len(n.Children) > 0 {
			panicf("platform: SetAccessibility: text node %d has children", n.ID)
		}
		if n.Kind != AccessRoot && n.ID == u.Root {
			panicf("platform: SetAccessibility: the Root node %d is a %v, not a root", n.ID, n.Kind)
		}
		for _, t := range [...]AccessToggle{n.Checked, n.Pressed, n.Selected, n.Expanded} {
			if t > ToggleMixed {
				panicf("platform: SetAccessibility: node %d has the invalid toggle %d", n.ID, t)
			}
		}
		for _, s := range n.Strings() {
			if !utf8.ValidString(*s) {
				panicf("platform: SetAccessibility: node %d has a string that is not valid UTF-8: %q", n.ID, *s)
			}
		}
		b := n.Bounds
		if !finite(b.X, b.Y, b.W, b.H) {
			panicf("platform: SetAccessibility: node %d has the bounds %v; coordinates must be finite", n.ID, b)
		}
		if o := n.Origin; !finite(o.X, o.Y) {
			panicf("platform: SetAccessibility: node %d has the origin %v; it must be finite", n.ID, o)
		}
		if n.Scroller == n.ID {
			panicf("platform: SetAccessibility: node %d is its own Scroller", n.ID)
		}
		if s := n.Scroll; !finite(s.X, s.Y, s.ViewW, s.ViewH, s.ContentW, s.ContentH) {
			panicf("platform: SetAccessibility: node %d has the scroll %+v; it must be finite", n.ID, s)
		}
		if b.W < 0 || b.H < 0 {
			panicf("platform: SetAccessibility: node %d has the bounds %v with a negative size", n.ID, b)
		}
		for _, c := range n.Children {
			if c == 0 {
				panicf("platform: SetAccessibility: node %d has a child with ID 0", n.ID)
			}
		}
		if slices.Contains(n.LabelledBy, 0) {
			panicf("platform: SetAccessibility: node %d is labelled by a node with ID 0", n.ID)
		}
	}
	if s := u.Selection; (s.Anchor.Node == 0) != (s.Focus.Node == 0) || s.Anchor.Offset < 0 || s.Focus.Offset < 0 {
		panicf("platform: SetAccessibility: the text selection %+v has one end or a negative offset", s)
	}
	for i, a := range u.Announcements {
		if !utf8.ValidString(a.Text) {
			panicf("platform: SetAccessibility: announcement %d is not valid UTF-8", i)
		}
	}
}

func finite(vs ...float32) bool {
	for _, v := range vs {
		if v != v || math.IsInf(float64(v), 0) {
			return false
		}
	}
	return true
}

// CheckAccessActionEvent returns why e could not come from a bridge, or
// "": an unknown action, node 0, a scroll or a number that is not finite,
// a negative selection offset or a range with one end.
func CheckAccessActionEvent(e AccessActionEvent) string {
	switch {
	case !e.Action.Valid():
		return fmt.Sprintf("unknown action %d", e.Action)
	case e.Node == 0:
		return "node 0"
	case e.DX != e.DX || e.DY != e.DY || math.IsInf(float64(e.DX), 0) || math.IsInf(float64(e.DY), 0):
		return fmt.Sprintf("scroll by %g, %g is not finite", e.DX, e.DY)
	case e.Number != e.Number || math.IsInf(e.Number, 0):
		return fmt.Sprintf("the number %g is not finite", e.Number)
	case e.Selection.Anchor < 0 || e.Selection.Focus < 0:
		return fmt.Sprintf("negative selection %+v", e.Selection)
	case (e.Range.Anchor.Node == 0) != (e.Range.Focus.Node == 0) || e.Range.Anchor.Offset < 0 || e.Range.Focus.Offset < 0:
		return fmt.Sprintf("invalid range %+v", e.Range)
	case !utf8.ValidString(e.Value):
		return "a value that is not valid UTF-8"
	}
	return ""
}

// AccessTree is an accessibility tree as a bridge holds it: the result of
// the updates applied so far. It is immutable: Apply returns a new tree,
// so a bridge can answer queries from one tree on other threads while the
// UI thread makes the next (ADR-246's push model). The nil *AccessTree is
// the empty tree, before the first update. Headless keeps one per window
// to check core's updates.
//
// The trees of successive updates share their structure (a persistent
// map, ADR-277): Apply costs about what the update changed, and a node the
// update did not name keeps its *AccessNode, so a bridge can tell the
// nodes that changed by pointer.
type AccessTree struct {
	nodes       idmap.Map[accessEntry]
	root, focus AccessID
	sel         AccessTextRange
}

// accessEntry is a node of an AccessTree and its parent (0 for the root).
type accessEntry struct {
	n      *AccessNode
	parent AccessID
}

// Apply returns the tree after update u (checked with CheckAccessUpdate
// first), and the IDs of the nodes it removed (no longer reachable from
// the root), in no particular order. It fails, leaving t as it is, when
// the update names a child that neither it nor t holds, when a node would
// be reached twice (two parents, or a cycle), when the Scroller of a node of
// the update is not an ancestor of it, or when Focus is not in the
// tree. Its cost follows the update: the nodes it holds, their children
// lists and the nodes it removes, not the tree's size (the first update,
// or one with a new root, builds the whole tree).
func (t *AccessTree) Apply(u *AccessUpdate) (*AccessTree, []AccessID, error) {
	CheckAccessUpdate(u)
	if t != nil && t.root == u.Root {
		if nt, removed, ok := t.applyDiff(u); ok {
			return nt, removed, nil
		}
	}
	return t.applyFull(u)
}

// applyFull is Apply walking the whole new tree from its root.
func (t *AccessTree) applyFull(u *AccessUpdate) (*AccessTree, []AccessID, error) {
	var old idmap.Map[accessEntry]
	if t != nil {
		old = t.nodes
	}
	changed := make(map[AccessID]*AccessNode, len(u.Nodes))
	for i := range u.Nodes {
		n := u.Nodes[i].Clone()
		changed[n.ID] = &n
	}
	get := func(id AccessID) *AccessNode {
		if n := changed[id]; n != nil {
			return n
		}
		e, _ := old.Get(uint64(id))
		return e.n
	}
	root := get(u.Root)
	if root == nil {
		return t, nil, fmt.Errorf("platform: AccessTree: the root %d is not in the tree", u.Root)
	}
	if root.Kind != AccessRoot {
		return t, nil, fmt.Errorf("platform: AccessTree: the root %d is a %v", u.Root, root.Kind)
	}
	var b idmap.Builder[accessEntry]
	type item struct{ id, parent AccessID }
	stack := []item{{u.Root, 0}}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		id := it.id
		n := get(id)
		if n == nil {
			return t, nil, fmt.Errorf("platform: AccessTree: node %d, a child of %d, is neither in the update nor in the tree", id, it.parent)
		}
		if _, dup := b.Get(uint64(id)); dup {
			return t, nil, fmt.Errorf("platform: AccessTree: node %d is reached twice (children of %d and of another node, or a cycle)", id, it.parent)
		}
		if n.Kind == AccessRoot && id != u.Root {
			return t, nil, fmt.Errorf("platform: AccessTree: node %d, a child of %d, is a root", id, it.parent)
		}
		b.Set(uint64(id), accessEntry{n: n, parent: it.parent})
		if !scrollerAbove(b.Get, n, it.parent) {
			return t, nil, fmt.Errorf("platform: AccessTree: the Scroller %d of node %d is not an ancestor of it", n.Scroller, id)
		}
		for i := len(n.Children) - 1; i >= 0; i-- {
			stack = append(stack, item{n.Children[i], id})
		}
	}
	nodes := b.Map()
	if !nodes.Has(uint64(u.Focus)) {
		return t, nil, fmt.Errorf("platform: AccessTree: the focus %d is not in the tree", u.Focus)
	}
	var removed []AccessID
	old.Range(func(k uint64, _ accessEntry) bool {
		if !nodes.Has(k) {
			removed = append(removed, AccessID(k))
		}
		return true
	})
	return &AccessTree{nodes: nodes, root: u.Root, focus: u.Focus, sel: u.Selection}, removed, nil
}

// applyDiff is Apply from the children lists the update changed: the
// nodes they dropped (and their subtrees) are removed, those they gained
// are new or move from the parent that dropped them. ok is false when the
// update is anything else (a child with two parents, a cycle, an unknown
// node, a node attached below one that leaves the tree, a focus outside
// it): applyFull then decides, with its error.
func (t *AccessTree) applyDiff(u *AccessUpdate) (nt *AccessTree, removed []AccessID, ok bool) {
	old := t.nodes
	changed := make(map[AccessID]*AccessNode, len(u.Nodes))
	for i := range u.Nodes {
		n := u.Nodes[i].Clone()
		changed[n.ID] = &n
	}
	lost := map[AccessID]AccessID{}   // a child dropped → the parent that dropped it
	gained := map[AccessID]AccessID{} // a child added → its new parent
	var set map[AccessID]struct{}
	for id, n := range changed {
		var was []AccessID
		if e, in := old.Get(uint64(id)); in {
			was = e.n.Children
		}
		if slices.Equal(was, n.Children) {
			continue
		}
		if set == nil {
			set = map[AccessID]struct{}{}
		}
		clear(set)
		for _, c := range n.Children {
			set[c] = struct{}{}
		}
		if len(set) != len(n.Children) {
			return nil, nil, false // a child listed twice
		}
		for _, c := range was {
			if _, kept := set[c]; !kept {
				lost[c] = id
			}
		}
		clear(set)
		for _, c := range was {
			set[c] = struct{}{}
		}
		for _, c := range n.Children {
			if _, had := set[c]; had {
				continue
			}
			if _, twice := gained[c]; twice {
				return nil, nil, false
			}
			gained[c] = id
		}
	}
	// Every child gained exists, and moves only from the parent that
	// dropped it.
	for c := range gained {
		if c == u.Root {
			return nil, nil, false
		}
		if e, in := old.Get(uint64(c)); in {
			if p, dropped := lost[c]; !dropped || p != e.parent {
				return nil, nil, false
			}
		} else if changed[c] == nil {
			return nil, nil, false
		}
	}
	// alive reports whether node id is in the new tree.
	const (
		unknown = iota
		visiting
		yes
		no
	)
	state := map[AccessID]uint8{u.Root: yes}
	var alive func(id AccessID) (bool, bool)
	alive = func(id AccessID) (in, valid bool) {
		switch state[id] {
		case yes:
			return true, true
		case no:
			return false, true
		case visiting:
			return false, false // a cycle
		}
		state[id] = visiting
		var p AccessID
		if g, ok := gained[id]; ok {
			p = g
		} else if _, dropped := lost[id]; !dropped {
			if e, in := old.Get(uint64(id)); in {
				p = e.parent
			}
		}
		in, valid = p != 0, true
		if in {
			in, valid = alive(p)
		}
		if in {
			state[id] = yes
		} else {
			state[id] = no
		}
		return in, valid
	}
	for _, p := range gained {
		if in, valid := alive(p); !in || !valid {
			return nil, nil, false
		}
	}
	if changed[u.Root] != nil && changed[u.Root].Kind != AccessRoot {
		return nil, nil, false
	}
	if _, in := changed[u.Focus]; !in && !old.Has(uint64(u.Focus)) {
		return nil, nil, false
	}
	if in, valid := alive(u.Focus); !in || !valid {
		return nil, nil, false
	}
	b := idmap.NewBuilder(old)
	// The nodes that leave: those dropped and not gained elsewhere, with
	// their subtrees (as the old tree has them), but for what moves.
	var drop func(id AccessID)
	drop = func(id AccessID) {
		if _, moved := gained[id]; moved {
			return
		}
		e, in := b.Get(uint64(id))
		if !in {
			return
		}
		b.Delete(uint64(id))
		removed = append(removed, id)
		for _, c := range e.n.Children {
			drop(c)
		}
	}
	for c := range lost {
		drop(c)
	}
	for id, n := range changed {
		in, valid := alive(id)
		if !valid {
			return nil, nil, false
		}
		if !in {
			continue // not reachable: not in the tree, as applyFull leaves it
		}
		p := AccessID(0)
		if id != u.Root {
			if g, ok := gained[id]; ok {
				p = g
			} else {
				e, _ := old.Get(uint64(id))
				p = e.parent
			}
		}
		b.Set(uint64(id), accessEntry{n: n, parent: p})
	}
	for c, p := range gained {
		if changed[c] != nil {
			continue
		}
		e, _ := old.Get(uint64(c))
		e.parent = p
		b.Set(uint64(c), e)
	}
	for id, n := range changed {
		if e, in := b.Get(uint64(id)); in && !scrollerAbove(b.Get, n, e.parent) {
			return nil, nil, false
		}
	}
	return &AccessTree{nodes: b.Map(), root: u.Root, focus: u.Focus, sel: u.Selection}, removed, true
}

// scrollerAbove reports whether the Scroller of n, a child of p, is p or an
// ancestor of it (get finds the nodes above n).
func scrollerAbove(get func(uint64) (accessEntry, bool), n *AccessNode, p AccessID) bool {
	if n.Scroller == 0 || n.Scroller == p {
		return true
	}
	for p != 0 {
		e, ok := get(uint64(p))
		if !ok {
			return false
		}
		if n.Scroller == e.n.Scroller {
			return true // it is above p already
		}
		if p = e.parent; n.Scroller == p {
			return true
		}
	}
	return false
}

// Root returns the ID of the root, 0 for the empty tree.
func (t *AccessTree) Root() AccessID {
	if t == nil {
		return 0
	}
	return t.root
}

// Focus returns the ID of the focused node (the root when no element has
// the focus), 0 for the empty tree.
func (t *AccessTree) Focus() AccessID {
	if t == nil {
		return 0
	}
	return t.focus
}

// Len returns the number of nodes.
func (t *AccessTree) Len() int {
	if t == nil {
		return 0
	}
	return t.nodes.Len()
}

// Node returns the node with ID id. The node must not be modified.
func (t *AccessTree) Node(id AccessID) (*AccessNode, bool) {
	if t == nil {
		return nil, false
	}
	e, ok := t.nodes.Get(uint64(id))
	return e.n, ok
}

// Parent returns the parent of node id (0 for the root) and whether the
// node is in the tree.
func (t *AccessTree) Parent(id AccessID) (AccessID, bool) {
	if t == nil {
		return 0, false
	}
	e, ok := t.nodes.Get(uint64(id))
	return e.parent, ok
}

// Language returns the language of node id, a BCP 47 tag: its own, else
// that of its nearest ancestor with one; "" when it is not known.
func (t *AccessTree) Language(id AccessID) string {
	for id != 0 {
		n, ok := t.Node(id)
		if !ok {
			return ""
		}
		if n.Language != "" {
			return n.Language
		}
		id, _ = t.Parent(id)
	}
	return ""
}

// accessFrame is what the nodes of a scroll container are measured from: where
// its content starts, and the part of the window where it shows, without size
// when that is nothing.
type accessFrame struct {
	at   Point
	clip Rect
}

// frame returns the frame of scroll container s, 0 for that of the window.
func (t *AccessTree) frame(s AccessID) accessFrame { return t.frameIn(s, t.Len()) }

// frameIn is frame through n containers at most: a node that moved without its
// Scroller could make a circle.
func (t *AccessTree) frameIn(s AccessID, n int) accessFrame {
	c, ok := t.Node(s)
	if !ok || n == 0 {
		if c, ok = t.Node(t.Root()); !ok {
			return accessFrame{}
		}
		return accessFrame{clip: c.Bounds}
	}
	f := t.frameIn(c.Scroller, n-1)
	return accessFrame{f.at.add(c.Origin), Intersect(f.clip, c.Bounds.moved(f.at))}
}

// Bounds returns the rectangle of node id in the window's logical pixels
// (AccessNode.Bounds, as its scroll containers place it), zero for a node that
// is not in the tree or has none. It is where the node is, also when a container
// clips it.
func (t *AccessTree) Bounds(id AccessID) Rect { return t.Place(id).Bounds }

// Clip returns the part of the window where node id can show: what its scroll
// containers leave of it, without size when that is nothing.
func (t *AccessTree) Clip(id AccessID) Rect {
	n, ok := t.Node(id)
	if !ok {
		return Rect{}
	}
	return t.frame(n.Scroller).clip
}

// AccessPlace is where a node is.
type AccessPlace struct {
	// Bounds is its rectangle in the window ([AccessTree.Bounds]).
	Bounds Rect
	// Shows is whether some of it is in its [AccessTree.Clip]; without an area,
	// whether its corner is.
	Shows bool
}

// Place returns where node id is, zero for one that is not in the tree.
func (t *AccessTree) Place(id AccessID) AccessPlace {
	n, ok := t.Node(id)
	if !ok {
		return AccessPlace{}
	}
	return n.placed(t.frame(n.Scroller))
}

// placed returns where n is, given the frame of its Scroller.
func (n *AccessNode) placed(f accessFrame) AccessPlace {
	r, clip := n.Bounds.moved(f.at), f.clip
	x, y := clip.X+clip.W, clip.Y+clip.H
	if r.W == 0 || r.H == 0 {
		return AccessPlace{r, r.X >= clip.X && r.Y >= clip.Y && r.X <= x && r.Y <= y}
	}
	return AccessPlace{r, clip.W > 0 && clip.H > 0 && r.Y < y && clip.Y < r.Y+r.H && r.X < x && clip.X < r.X+r.W}
}

// Layout returns the layout of the text of node id with its boxes in the
// window's logical pixels, nil without one.
func (t *AccessTree) Layout(id AccessID) *AccessTextLayout {
	n, ok := t.Node(id)
	if !ok || n.Layout == nil {
		return nil
	}
	return n.Layout.Moved(t.frame(n.Scroller).at)
}

// Moved calls f, in tree order, for the nodes that an update moved in the
// window, showed or hid without holding them: those in a scroll container, or in
// the window, that it scrolled or gave another size. old is the tree before the
// update and changed are the nodes of it.
func (t *AccessTree) Moved(old *AccessTree, changed []AccessID, f func(n *AccessNode, was, now AccessPlace)) {
	tops := map[AccessID]struct{}{}
	for _, id := range changed {
		n, ok := t.Node(id)
		if o, was := old.Node(id); ok && was && (n.Origin != o.Origin || n.Scroller != o.Scroller || n.Bounds != o.Bounds && t.scrolls(n)) {
			tops[id] = struct{}{}
		}
	}
	scroller := AccessID(0)
	a, b := old.frame(0), t.frame(0) // of scroller, that of the last one
	var walk func(id AccessID)
	walk = func(id AccessID) {
		n, _ := t.Node(id)
		// Apply gives a new pointer to the nodes of the update.
		if o, _ := old.Node(id); o == n {
			if n.Scroller != scroller {
				scroller = n.Scroller
				a, b = old.frame(scroller), t.frame(scroller)
			}
			if a != b {
				if was, now := n.placed(a), n.placed(b); a.at != b.at || was.Shows != now.Shows {
					f(n, was, now)
				}
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, id := range changed {
		if _, top := tops[id]; !top {
			continue
		}
		up, _ := t.Parent(id)
		for up != 0 {
			if _, in := tops[up]; in {
				break
			}
			up, _ = t.Parent(up)
		}
		if up == 0 { // else that one's walk has it
			walk(id)
		}
	}
}

// scrolls reports whether what n holds is cut by its size: it is a scroll
// container, or the root, which has the window's.
func (t *AccessTree) scrolls(n *AccessNode) bool {
	if n.Kind == AccessRoot || n.Has(AccessScrollable) || n.Origin != (Point{}) {
		return true
	}
	if len(n.Children) == 0 {
		return false
	}
	// One with overflow: hidden has only this when its content starts where that
	// of the container around it does.
	c, ok := t.Node(n.Children[0])
	return ok && c.Scroller == n.ID
}

// Walk calls f for every node in tree order, with its depth (0 for the
// root); when f returns false the node's descendants are skipped.
func (t *AccessTree) Walk(f func(n *AccessNode, depth int) bool) {
	if t == nil {
		return
	}
	var walk func(id AccessID, depth int)
	walk = func(id AccessID, depth int) {
		n, _ := t.Node(id)
		if !f(n, depth) {
			return
		}
		for _, c := range n.Children {
			walk(c, depth+1)
		}
	}
	walk(t.root, 0)
}

// String returns the tree as indented lines, for tests and debugging:
// each node's kind or role, its quoted name or text, and its states.
func (t *AccessTree) String() string {
	var b strings.Builder
	t.Walk(func(n *AccessNode, depth int) bool {
		b.WriteString(strings.Repeat("  ", depth))
		switch n.Kind {
		case AccessElement:
			b.WriteString(n.Role)
		default:
			b.WriteString(n.Kind.String())
		}
		if n.Name != "" {
			fmt.Fprintf(&b, " %q", n.Name)
		}
		if n.Text != "" {
			fmt.Fprintf(&b, " %q", n.Text)
		}
		if n.Value != "" {
			fmt.Fprintf(&b, " value=%q", n.Value)
		}
		if n.States != 0 {
			fmt.Fprintf(&b, " [%v]", n.States)
		}
		b.WriteByte('\n')
		return true
	})
	return b.String()
}
