package webhtml

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/style"
)

// The checkboxes, radios, selects and files of a form that the browser sends by
// itself (ADR-425, ADR-438). In Tela each is a button to which package aria gives
// the behavior; here a field of HTML has it. The element keeps its classes and what
// is in it, and the field lies over it, first in it and unseen; checked: and
// focus-visible: are then those of the field (conditionCSS). A select and a file are
// seen: they show their own text, in the place of the one in the element.

// isPick reports whether n is written with such a field.
func isPick(n *core.MarkupNode, p *place) bool {
	return n.Choice != nil && n.Choice.Name != "" && p.form != nil && !p.inLink && !p.inButton
}

// pickTag returns the element around the field of n, and adds the classes that
// make it what its own would be. A label names the field with its text and takes
// the presses on its border, but a label is not for another.
func (e *emitter) pickTag(n *core.MarkupNode, p *place, r *rule, classes []string) (string, []string) {
	e.picks = true
	classes = append(classes, "tela-pick")
	if n.Kind == style.KindButton {
		classes = append(classes, "tela-button")
		block := r.display == "block" || r.display == "flow-root"
		if block || r.display == "inline-block" {
			classes = append(classes, "tela-middle")
		}
		if p.inBlock && (block || r.display == "flex" || r.display == "grid") {
			classes = append(classes, "tela-fit")
		}
	} else {
		classes = append(classes, "tela-block")
	}
	if p.inLabel || n.Choice.Kind >= core.ChoiceSelect {
		return "span", classes
	}
	return "label", classes
}

// pickNeeds notes what the choice n, which is no field of HTML unless pick, needs
// of a program.
func (e *emitter) pickNeeds(n *core.MarkupNode, p *place, pick bool) {
	c, why := n.Choice, ""
	switch {
	case n.Disabled || p.form == nil:
		return
	case c.Name == "":
		why = "without a Name in a form of web.SubmitTo: with one the browser sends it by itself"
	case pick && c.Followed && !c.ReadOnly:
		why = "whose value the app has or follows (Checked, Indeterminate, Value, Bind, On...Change): with only a default the browser keeps it"
	default:
		return
	}
	// Once for the radios of a group.
	if s := "a " + c.Kind.String() + " " + why + " (" + where(n) + ")"; !slices.Contains(e.page.Needs, s) {
		e.page.Needs = append(e.page.Needs, s)
	}
}

// pick writes the field of n, whose rule is r, in the place p of what is in n.
func (e *emitter) pick(n *core.MarkupNode, r *rule, p place) {
	c, form := n.Choice, p.form
	if !form.Takes(c.Name) {
		e.warn(n, "the request of the form has no field %q", c.Name)
	}
	// What the visitor chose, as in field.
	was, sent := "", false
	again := form.answered && !c.ReadOnly && !n.Disabled && r.display != "none"
	if again {
		if i := slices.IndexFunc(form.was, func(f core.FormField) bool { return f.Name == c.Name }); i >= 0 {
			was, sent = form.was[i].Value, true
		}
	}
	switch c.Kind {
	case core.ChoiceSelect:
		e.html.WriteString("<select")
		icons := map[int]*core.MarkupNode{}
		for _, k := range n.Children {
			if k.Option > 0 {
				icons[k.Option-1] = k
			}
		}
		if len(icons) > 0 {
			e.rich = true
			e.attr("class", "tela-rich")
		}
		e.pickAttrs(n)
		if len(icons) > 0 {
			// What a browser with appearance: base-select shows closed; the others
			// leave out all in a select but the options, and in those but the text.
			e.html.WriteString("<button><selectedcontent></selectedcontent></button>")
		}
		p.inOption = true
		e.options(c, was, sent, func(i int) {
			if k := icons[i]; k != nil {
				e.element(k, p)
			}
		})
		return
	case core.ChoiceFile:
		e.html.WriteString(`<input type="file"`)
		if c.Accept != "" {
			e.attr("accept", c.Accept)
		}
		e.pickAttrs(n)
		return
	}
	on := c.On
	switch {
	case c.Kind == core.ChoiceCheckbox && again:
		on = sent // one that is not checked is not sent
	case sent:
		on = was == c.Value
	}
	e.html.WriteString("<input")
	e.attr("type", c.Kind.String())
	if c.Kind == core.ChoiceRadio {
		e.attr("value", c.Value)
	}
	if on {
		e.html.WriteString(" checked")
	}
	// HTML has no such field that is read-only: the others of a group cannot be
	// chosen, and what a checkbox sends is in another field.
	fixed := c.ReadOnly && (c.Kind == core.ChoiceCheckbox || !on)
	if fixed && !n.Disabled {
		e.html.WriteString(" disabled")
	}
	e.pickAttrs(n)
	if fixed && on && !n.Disabled {
		e.html.WriteString(`<input type="hidden"`)
		e.attr("name", c.Name)
		e.attr("value", core.CheckedValue)
		e.html.WriteByte('>')
	}
}

// pickAttrs writes the attributes of the field of n that are not of its kind, and
// ends its tag.
func (e *emitter) pickAttrs(n *core.MarkupNode) {
	c := n.Choice
	e.attr("name", c.Name)
	if id, ok := e.ids[n]; ok {
		e.attr("id", id)
	}
	role := ""
	if n.Role == "switch" {
		role = n.Role
	}
	var attrs []core.MarkupAttr
	for _, a := range n.Attrs {
		switch a.Name {
		case "aria-checked", "aria-disabled", "aria-expanded", "aria-haspopup":
			// The field says it, as it is.
		default:
			attrs = append(attrs, a)
		}
	}
	var refs []core.MarkupRef
	for _, ref := range n.Refs {
		// What a select shows is its value, and not its name too.
		ref.To = slices.DeleteFunc(slices.Clone(ref.To), func(to *core.MarkupNode) bool { return within(n, to) })
		if ref.Name != "aria-controls" {
			refs = append(refs, ref)
		}
	}
	e.says(role, attrs, refs)
	if n.HasTab && n.Tab != 0 && c.Kind != core.ChoiceRadio { // the browser goes to one of a group
		e.attr("tabindex", strconv.Itoa(n.Tab))
	}
	if n.AutoFocus {
		e.html.WriteString(" autofocus")
	}
	if n.Disabled {
		e.html.WriteString(" disabled")
	}
	e.html.WriteByte('>')
}

// within reports whether to is n or in it.
func within(n, to *core.MarkupNode) bool {
	return n == to || slices.ContainsFunc(n.Children, func(c *core.MarkupNode) bool { return within(c, to) })
}

// options writes the options of a select and its end. The one with the value was
// is on, if it was sent. icon writes that of an option.
func (e *emitter) options(c *core.MarkupChoice, was string, sent bool, icon func(i int)) {
	all := c.Options()
	on := slices.IndexFunc(all, func(o core.ChoiceOption) bool { return o.On })
	if sent {
		if i := slices.IndexFunc(all, func(o core.ChoiceOption) bool { return o.Value == was && !o.Disabled }); i >= 0 {
			on = i
		}
	}
	if on < 0 {
		// Without one that is on, a browser takes the first. It sends none that is
		// disabled, and the list has none that is hidden.
		e.html.WriteString(`<option value="" selected disabled hidden>`)
		e.text(c.Placeholder)
		e.html.WriteString("</option>")
	}
	group := ""
	for i, o := range all {
		if c.Group != nil {
			if g := c.Group(i); g != group {
				if group != "" {
					e.html.WriteString("</optgroup>")
				}
				if group = g; g != "" {
					e.html.WriteString("<optgroup")
					e.attr("label", g)
					e.html.WriteByte('>')
				}
			}
		}
		e.html.WriteString("<option")
		// Without a value it sends its text, as the browser trims it.
		if o.Value != o.Label || o.Value != strings.Join(strings.Fields(o.Value), " ") {
			e.attr("value", o.Value)
		}
		if i == on {
			e.html.WriteString(" selected")
		}
		if o.Disabled {
			e.html.WriteString(" disabled")
		}
		e.html.WriteByte('>')
		icon(i)
		e.text(o.Label)
		e.html.WriteString("</option>")
	}
	if group != "" {
		e.html.WriteString("</optgroup>")
	}
	e.html.WriteString("</select>")
}

// pickWidth is a style with room for each option of the select n, whose element
// may be as wide as its text: a page is not laid out again when another is chosen.
func pickWidth(n *core.MarkupNode) string {
	widest := textWidth(n.Choice.Placeholder)
	for _, o := range n.Choice.Options() {
		widest = max(widest, textWidth(o.Label))
	}
	return "--tela-width:" + strconv.FormatFloat(widest, 'f', 1, 64) + "em"
}

// textWidth is about how wide s is, in em, and rather more than less: only the
// browser knows the font.
func textWidth(s string) (w float64) {
	for _, r := range s {
		switch {
		case r >= 0x1100: // Hangul, CJK, emoji
			w += 1.1
		case strings.ContainsRune("mwMW%@", r):
			w += 0.95
		case strings.ContainsRune(" iIjlftr.,:;'!|()", r):
			w += 0.4
		case unicode.IsUpper(r):
			w += 0.75
		default:
			w += 0.6
		}
	}
	return w
}

// overText returns the children of a select with the texts of its own in elements,
// which the text of the field takes the place of.
func overText(kids []*core.MarkupNode) []*core.MarkupNode {
	kids = slices.Clone(kids)
	for i, k := range kids {
		if k.IsText {
			kids[i] = &core.MarkupNode{Kind: style.KindSpan, Children: []*core.MarkupNode{k}}
		}
	}
	return kids
}
