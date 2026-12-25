package core

import (
	"math"

	"github.com/kuronosu/tela/internal/semantics"
)

// The props of the semantics tree (semantics.go): React's role and aria-*
// attributes, and Img's alt text. They change nothing on screen.

// ariaProps are the semantics props of a primitive node, allocated by the
// first one applied.
type ariaProps struct {
	role        string // as given (a space-separated fallback list)
	label       string
	labelFn     func() string // AriaLabelFn (aria_live.go); label is "" then
	hasLabel    bool
	labelledBy  []*elemRef
	describedBy *elemRef
	desc        string
	hidden      bool
	hiddenSet   bool
	checked     semantics.Toggle
	pressed     semantics.Toggle
	selected    semantics.Toggle
	expanded    semantics.Toggle
	w           *ariaWidget // the widget props (ariawidget.go)
	x           *ariaA11y   // live regions, shortcuts, sets (aria_live.go)
	disabled    semantics.Toggle
	required    semantics.Toggle // AriaRequired, AriaReadOnly, AriaBusy, AriaInvalid and AriaSort (aria_state.go)
	readOnly    semantics.Toggle
	busy        semantics.Toggle
	invalid     semantics.Toggle
	sort        string // "ascending", "descending", "other"; "" unset or none
	current     string // AriaCurrent: "page", "step", "location", "date", "time", "true"; "" unset or false
	level       int32
	rowCount    int32 // AriaRowCount; 0 unset
	rowIndex    int32 // AriaRowIndex; 0 unset
	colCount    int32 // AriaColCount, AriaColIndex, AriaColSpan and AriaRowSpan; 0 unset
	colIndex    int32
	colSpan     int32
	rowSpan     int32
	rng         semantics.Range
	nowFn       func() float64 // AriaValueNowFn (aria_live.go); rng.HasNow is false then
	valueText   string
	textFn      func() string // AriaValueTextFn (aria_live.go); hasText is false then
	hasText     bool
	alt         string
	hasAlt      bool
}

// aria returns the semantics props of d, allocating them.
func (d *desc) ariaProps() *ariaProps {
	if d.aria == nil {
		d.aria = &ariaProps{}
	}
	return d.aria
}

func ariaProp(name string, f func(a *ariaProps)) Prop {
	return Prop{name: name, apply: func(d *desc) { f(d.ariaProps()) }}
}

// Role sets the ARIA role of a primitive (WAI-ARIA 1.2), overriding its
// implicit one: Role("switch"), Role("dialog"). A space-separated list
// takes its first valid role, as in HTML. In dev mode an unknown role
// panics with the closest valid one; otherwise unknown roles are ignored
// and the implicit role applies. "none" and "presentation" remove the
// element's own role unless it is focusable or labelled (ARIA's
// presentational role conflict resolution).
func Role(role string) Prop {
	if devMaybe() {
		// The check first: devNow costs more (a look at the stack while
		// Trees of both modes exist), and roles are rarely wrong.
		if msg := CheckRole(role); msg != "" && devNow() {
			panic(msg)
		}
	}
	return ariaProp("Role", func(a *ariaProps) { a.role = role })
}

// AriaLabel sets the accessible name of a primitive (aria-label). It wins
// over the name from content and Alt; AriaLabelledBy wins over it.
// AriaLabel and AriaLabelFn replace each other.
func AriaLabel(label string) Prop {
	return ariaProp("AriaLabel", func(a *ariaProps) { a.label, a.labelFn, a.hasLabel = label, nil, true })
}

// AriaLabelledBy names a primitive with the text of the element r is
// attached to (aria-labelledby): its AriaLabel, or its content. With
// more references, the name is the text of each one that is mounted, in
// the order given and joined by a space (aria-labelledby="a b"); a
// reference to the primitive itself contributes its own AriaLabel.
func AriaLabelledBy(r ElementRef, more ...ElementRef) Prop {
	refs := make([]*elemRef, 0, 1+len(more))
	for _, x := range append([]ElementRef{r}, more...) {
		if x.r == nil {
			panic("tela: AriaLabelledBy(zero ElementRef): pass an ElementRef from tela.UseElementRef attached with Ref to the labelling element")
		}
		refs = append(refs, x.r)
	}
	return ariaProp("AriaLabelledBy", func(a *ariaProps) { a.labelledBy = refs })
}

// AriaDescription sets the accessible description (aria-description).
func AriaDescription(s string) Prop {
	return ariaProp("AriaDescription", func(a *ariaProps) { a.desc = s })
}

// AriaDescribedBy describes a primitive with the text of the element r is
// attached to (aria-describedby), the way a tooltip describes its
// trigger; AriaDescription wins over it.
func AriaDescribedBy(r ElementRef) Prop {
	if r.r == nil {
		panic("tela: AriaDescribedBy(zero ElementRef): pass an ElementRef from tela.UseElementRef attached with Ref to the describing element")
	}
	return ariaProp("AriaDescribedBy", func(a *ariaProps) { a.describedBy = r.r })
}

// AriaHidden hides a primitive and its subtree from the semantics tree
// when true (aria-hidden), without changing what is painted.
func AriaHidden(hidden bool) Prop {
	return ariaProp("AriaHidden", func(a *ariaProps) { a.hidden, a.hiddenSet = hidden, true })
}

// AriaChecked sets the checked state of a checkbox, radio, switch or
// option (aria-checked).
func AriaChecked(checked bool) Prop {
	return ariaProp("AriaChecked", func(a *ariaProps) { a.checked = semantics.Of(checked) })
}

// AriaCheckedMixed sets the checked state of a checkbox to mixed
// (aria-checked="mixed"): some of what it stands for is selected. It and
// AriaChecked replace each other.
func AriaCheckedMixed() Prop {
	return ariaProp("AriaCheckedMixed", func(a *ariaProps) { a.checked = semantics.ToggleMixed })
}

// AriaPressed sets the pressed state of a toggle button (aria-pressed).
func AriaPressed(pressed bool) Prop {
	return ariaProp("AriaPressed", func(a *ariaProps) { a.pressed = semantics.Of(pressed) })
}

// AriaSelected sets the selected state of a tab, option, row or cell
// (aria-selected).
func AriaSelected(selected bool) Prop {
	return ariaProp("AriaSelected", func(a *ariaProps) { a.selected = semantics.Of(selected) })
}

// AriaExpanded sets whether the element a button, link or combobox
// controls is expanded (aria-expanded).
func AriaExpanded(expanded bool) Prop {
	return ariaProp("AriaExpanded", func(a *ariaProps) { a.expanded = semantics.Of(expanded) })
}

// AriaDisabled marks a primitive and its descendants disabled in the
// semantics tree (aria-disabled) without making them inert, unlike
// Disabled.
func AriaDisabled(disabled bool) Prop {
	return ariaProp("AriaDisabled", func(a *ariaProps) { a.disabled = semantics.Of(disabled) })
}

// AriaLevel sets the level of a heading (for Role("heading"); H1 to H6
// keep their own), list item, row or tree item (aria-level). Levels below
// 1 are ignored.
func AriaLevel(level int) Prop {
	l := int32(max(min(level, math.MaxInt32), 0))
	return ariaProp("AriaLevel", func(a *ariaProps) { a.level = l })
}

// AriaRowCount sets the total number of rows of a table, grid or treegrid
// (aria-rowcount), for one that has only some of its rows in the tree, such
// as a virtualized table (header and footer rows count); -1 says the total is
// unknown. 0 is ignored.
func AriaRowCount(n int) Prop {
	c := int32(max(min(n, math.MaxInt32), -1))
	return ariaProp("AriaRowCount", func(a *ariaProps) { a.rowCount = c })
}

// AriaRowIndex sets the position of a row in its table (aria-rowindex), counting
// from 1, for a table that has only some of its rows in the tree. Indices
// below 1 are ignored.
func AriaRowIndex(i int) Prop {
	c := int32(max(min(i, math.MaxInt32), 0))
	return ariaProp("AriaRowIndex", func(a *ariaProps) { a.rowIndex = c })
}

// AriaColCount and AriaColIndex are AriaRowCount and AriaRowIndex of the
// columns: the total of a table that has only some of them in the tree
// (aria-colcount), and the column of a cell, counting from 1
// (aria-colindex), for a cell that is not in the one after the cell before
// it. AriaColSpan and AriaRowSpan set how many columns and rows a cell covers
// (aria-colspan, aria-rowspan), which its classes (col-span-2) do not say.
// Values below 1 are ignored, but for a count of -1.
func AriaColCount(n int) Prop {
	c := int32(max(min(n, math.MaxInt32), -1))
	return ariaProp("AriaColCount", func(a *ariaProps) { a.colCount = c })
}

// AriaColIndex: see AriaColCount.
func AriaColIndex(i int) Prop {
	c := int32(max(min(i, math.MaxInt32), 0))
	return ariaProp("AriaColIndex", func(a *ariaProps) { a.colIndex = c })
}

// AriaColSpan: see AriaColCount.
func AriaColSpan(n int) Prop {
	c := int32(max(min(n, math.MaxInt32), 0))
	return ariaProp("AriaColSpan", func(a *ariaProps) { a.colSpan = c })
}

// AriaRowSpan: see AriaColCount.
func AriaRowSpan(n int) Prop {
	c := int32(max(min(n, math.MaxInt32), 0))
	return ariaProp("AriaRowSpan", func(a *ariaProps) { a.rowSpan = c })
}

// AriaValueNow sets the current value of a range widget (aria-valuenow).
// AriaValueNow and AriaValueNowFn replace each other.
func AriaValueNow(v float64) Prop {
	return ariaProp("AriaValueNow", func(a *ariaProps) { a.rng.Now, a.rng.HasNow, a.nowFn = v, true, nil })
}

// AriaValueMin sets the minimum value of a range widget (aria-valuemin).
func AriaValueMin(v float64) Prop {
	return ariaProp("AriaValueMin", func(a *ariaProps) { a.rng.Min, a.rng.HasMin = v, true })
}

// AriaValueMax sets the maximum value of a range widget (aria-valuemax).
func AriaValueMax(v float64) Prop {
	return ariaProp("AriaValueMax", func(a *ariaProps) { a.rng.Max, a.rng.HasMax = v, true })
}

// AriaValueText sets the human-readable value of a range widget
// (aria-valuetext): "50%", "Medium". AriaValueText and AriaValueTextFn
// replace each other.
func AriaValueText(s string) Prop {
	return ariaProp("AriaValueText", func(a *ariaProps) { a.valueText, a.hasText, a.textFn = s, true, nil })
}

// Alt sets the alternative text of an Img, its accessible name. Alt("")
// marks a decorative image, which the semantics tree leaves out (role
// presentation).
func Alt(text string) Prop {
	return ariaProp("Alt", func(a *ariaProps) { a.alt, a.hasAlt = text, true })
}
