package webhtml_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/webhtml"
	"github.com/kuronosu/tela/kit"

	. "github.com/kuronosu/tela/h"
)

// inForm renders kids in a form that the browser sends, as the answer to what was
// sent in it, if anything.
func inForm(t *testing.T, sent []core.FormField, kids ...tela.Child) (body string, p *webhtml.Page) {
	t.Helper()
	to := &core.FormAction{Key: "f:0", Takes: func(name string) bool { return name != "nowhere" }}
	var was *core.SentForm
	if sent != nil {
		was = &core.SentForm{Key: "f:0", Fields: sent}
	}
	p, err := webhtml.New(webhtml.Options{Served: true}).RenderFor(t.Context(), core.NodeOf(tela.C(func() tela.Node {
		return Form(core.SubmitTo(to), Fragment(kids...))
	})), "/", was)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ = strings.Cut(p.Body, `value="f:0:0">`)
	body, _, _ = strings.Cut(body, "</form>")
	return body, p
}

func checkbox(o aria.ToggleOptions, kids ...tela.Child) tela.Node {
	return tela.C(func() tela.Node {
		return Button(append([]tela.Child{aria.UseCheckbox(o).Props}, kids...)...)
	})
}

func radios(o aria.RadioGroupOptions[int], kids ...tela.Child) tela.Node {
	return tela.C(func() tela.Node {
		o.Keys = []int{1, 2}
		g := aria.UseRadioGroup(o)
		return Div(g.Props, Button(append([]tela.Child{g.RadioProps(1)}, kids...)...), Button(g.RadioProps(2), Name("n"), Text("Two")))
	})
}

func fruit(name, def string, disabled ...string) tela.Node {
	return kit.Select[string]{Name: name, AriaLabel: "Fruit", Placeholder: "One", DefaultValue: ptr(def), Items: []kit.SelectItem[string]{
		{Value: "fig", Label: "fig"}, {Value: "a b", Label: "A <b>", Group: "G"}, {Value: "c", Label: "C", Group: "G", Disabled: len(disabled) > 0}, {Value: "d", Label: "D"}}}
}

var anIcon = tela.Icon{SVG: `<svg viewBox="0 0 1 1"><path d="M0 0"/></svg>`}

func ptr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

var anID = regexp.MustCompile(` id="[^"]*"`)

// fieldsOf returns only the fields of a body, without their ids, and what is in a
// select.
func fieldsOf(body string) string {
	var out []string
	for rest := body; ; {
		i := strings.Index(rest, "<input")
		if j := strings.Index(rest, "<select"); j >= 0 && (i < 0 || j < i) {
			end := strings.Index(rest, "</select>") + len("</select>")
			out, rest = append(out, rest[j:end]), rest[end:]
			continue
		}
		if i < 0 {
			return anID.ReplaceAllString(strings.Join(out, ""), "")
		}
		end := i + strings.IndexByte(rest[i:], '>') + 1
		out, rest = append(out, rest[i:end]), rest[end:]
	}
}

// Each choice with a Name is a field of HTML in a form that the browser sends.
func TestChoiceFields(t *testing.T) {
	const list = `<option>fig</option><optgroup label="G"><option value="a b">A &lt;b&gt;</option><option value="c">C</option></optgroup><option value="d">D</option></select>`
	for _, c := range []struct {
		name string
		node tela.Node
		want string
	}{
		{"checkbox", checkbox(aria.ToggleOptions{}, Name("a"), ID("x"), AriaRequired(true), TabIndex(3), Class("peer p-1"), Text("A")),
			`<label class="t0 peer tela-pick tela-button tela-middle"><input type="checkbox" name="a" id="x" aria-required="true" tabindex="3">A</label>`},
		{"checked", checkbox(aria.ToggleOptions{DefaultSelected: true}, Name("a")), `<input type="checkbox" checked name="a">`},
		{"disabled", checkbox(aria.ToggleOptions{DefaultSelected: true, Disabled: true}, Name("a")), `<input type="checkbox" checked name="a" disabled>`},
		{"read-only", checkbox(aria.ToggleOptions{DefaultSelected: true, ReadOnly: true}, Name("a")), `<input type="checkbox" checked disabled name="a" aria-readonly="true"><input type="hidden" name="a" value="on">`},
		{"read-only, off", checkbox(aria.ToggleOptions{ReadOnly: true}, Name("a")), `<input type="checkbox" disabled name="a" aria-readonly="true">`},
		{"switch", kit.Switch{Name: "a", AriaLabel: "A", DefaultChecked: true}, `<input type="checkbox" checked name="a" role="switch" aria-label="A">`},
		{"in a label", Label(checkbox(aria.ToggleOptions{}, Name("a")), Text("A")), `<label><span class="tela-pick tela-button tela-middle"><input type="checkbox" name="a" id="t0"></span>A</label>`},
		{"radios", radios(aria.RadioGroupOptions[int]{DefaultValue: new(2)}, Name("n")), `<input type="radio" value="1" name="n"><input type="radio" value="2" checked name="n">`},
		{"read-only radios", radios(aria.RadioGroupOptions[int]{DefaultValue: new(2), ReadOnly: true}, Name("n")), `<input type="radio" value="1" disabled name="n"><input type="radio" value="2" checked name="n">`},
		{"select", fruit("a", ""), `<select name="a" aria-label="Fruit"><option value="" selected disabled hidden>One</option>` + list},
		{"chosen", fruit("a", "d"), `<select name="a" aria-label="Fruit">` + strings.Replace(list, `"d"`, `"d" selected`, 1)},
		{"file", kit.FileInput{Name: "a", ID: "x", AriaLabel: "A", Filters: []desktop.FileFilter{{Name: "P", Patterns: []string{"*.png", "*.jpg"}}}}, `<input type="file" accept=".png,.jpg" name="a" aria-label="A">`},
		{"file, disabled", kit.FileInput{Name: "a", Disabled: true}, `<input type="file" name="a" disabled>`},
		{"icons", kit.Select[string]{Name: "a", DefaultValue: new("c"), Items: []kit.SelectItem[string]{{Value: "b", Label: "B", Icon: anIcon}, {Value: "c", Label: "C"}}},
			`<select class="tela-rich" name="a"><button><selectedcontent></selectedcontent></button><option value="b"><span><svg viewBox="0 0 1 1" class="t1" aria-hidden="true"><path d="M0 0"></path></svg></span>B</option><option value="c" selected>C</option></select>`},
		{"chosen, disabled", fruit("a", "c", "c"), `<select name="a" aria-label="Fruit">` + strings.Replace(list, `"c"`, `"c" selected disabled`, 1)},
	} {
		body, p := inForm(t, nil, c.node)
		if !strings.HasPrefix(c.want, "<label") {
			body = fieldsOf(body)
		}
		if body != c.want {
			t.Errorf("%s:\n%s\nand not\n%s", c.name, body, c.want)
		}
		if !p.Static() || len(p.Warnings) > 0 {
			t.Errorf("%s: needs %q, warnings %q", c.name, p.Needs, p.Warnings)
		}
	}
}

// After an error the page has what was chosen, where it may be of the visitor.
func TestChoicesSentAgain(t *testing.T) {
	sent := func(pairs ...string) (all []core.FormField) {
		all = []core.FormField{}
		for i := 0; i < len(pairs); i += 2 {
			all = append(all, core.FormField{Name: pairs[i], Value: pairs[i+1]})
		}
		return all
	}
	const on, off = `<input type="checkbox" checked name="a">`, `<input type="checkbox" name="a">`
	for _, c := range []struct {
		name string
		node tela.Node
		sent []core.FormField
		want string // a part
	}{
		{"checked", checkbox(aria.ToggleOptions{}, Name("a")), sent("a", "on"), on},
		{"unchecked", checkbox(aria.ToggleOptions{DefaultSelected: true}, Name("a")), sent(), off},
		{"disabled", checkbox(aria.ToggleOptions{DefaultSelected: true, Disabled: true}, Name("a")), sent(), `checked name="a" disabled>`},
		{"read-only", checkbox(aria.ToggleOptions{ReadOnly: true}, Name("a")), sent("a", "on"), `<input type="checkbox" disabled name="a" aria-readonly="true">`},
		{"hidden", checkbox(aria.ToggleOptions{DefaultSelected: true}, Name("a"), Class("hidden")), sent(), on},
		{"radio", radios(aria.RadioGroupOptions[int]{DefaultValue: new(2)}, Name("n")), sent("n", "1"), `<input type="radio" value="1" checked name="n"><input type="radio" value="2" name="n">`},
		{"no such radio", radios(aria.RadioGroupOptions[int]{DefaultValue: new(2)}, Name("n")), sent("m", "1"), `<input type="radio" value="2" checked name="n">`},
		{"select", fruit("a", "d"), sent("a", "a b"), `<option value="a b" selected>`},
		{"select, first", fruit("a", ""), sent("a", "c"), `"Fruit"><option>fig</option><optgroup label="G"><option value="a b">A &lt;b&gt;</option><option value="c" selected>`},
		{"a disabled option", fruit("a", "d", "c"), sent("a", "c"), `<option value="d" selected>`},
		{"no such option", fruit("a", "d"), sent("a", "<x>"), `<option value="d" selected>`},
	} {
		body, _ := inForm(t, c.sent, c.node)
		if got := fieldsOf(body); !strings.Contains(got, c.want) || strings.Count(got, "selected") > 1 {
			t.Errorf("%s:\n%s\nhas no\n%s", c.name, got, c.want)
		}
	}
}

// What only the program can do is said, once and with the way out.
func TestChoiceNeeds(t *testing.T) {
	const follows = "whose value the app has or follows"
	set := func(bool) {}
	for _, c := range []struct {
		name string
		node tela.Node
		want string // "" for a page without needs
	}{
		{"controlled", kit.Checkbox{Name: "a", Checked: new(true)}, "a checkbox " + follows},
		{"bound", tela.C(func() tela.Node { return kit.Checkbox{Name: "a", Bind: tela.UseValue(false)} }), "a checkbox " + follows},
		{"a func for its changes", kit.Switch{Name: "a", OnCheckedChange: set}, "a checkbox " + follows},
		{"controlled radios", kit.RadioGroup[int]{Name: "a", Value: new(1), Items: []kit.RadioItem[int]{{Value: 1, Label: "A"}, {Value: 2, Label: "B"}}}, "a radio " + follows},
		{"a followed select", kit.Select[int]{Name: "a", OnValueChange: func(int) {}, Items: []kit.SelectItem[int]{{Value: 1, Label: "A"}}}, "a select " + follows},
		{"no name", kit.Checkbox{}, "a checkbox without a Name in a form of web.SubmitTo"},
		{"no name, disabled", kit.Checkbox{Disabled: true}, ""},
		{"controlled, disabled", kit.Checkbox{Name: "a", Checked: new(true), Disabled: true}, ""},
		{"controlled, read-only", checkbox(aria.ToggleOptions{Selected: new(true), ReadOnly: true}, Name("a")), ""},
		{"an event of the app", checkbox(aria.ToggleOptions{}, Name("a"), OnClick(func() {})), "a handler of click"},
	} {
		_, p := inForm(t, nil, c.node)
		if c.want == "" && !p.Static() || c.want != "" && (len(p.Needs) != 1 || !strings.Contains(p.Needs[0], c.want)) {
			t.Errorf("%s: needs %q, want %q", c.name, p.Needs, c.want)
		}
	}
	if _, p := inForm(t, nil, checkbox(aria.ToggleOptions{}, Name("nowhere"))); len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0], `the request of the form has no field "nowhere"`) {
		t.Errorf("the warnings are %q", p.Warnings)
	}
	// The icons of the options are only in those.
	p := render(t, webhtml.Options{Served: true}, "/", tela.C(func() tela.Node {
		return Form(kit.Select[string]{Name: "a", Items: []kit.SelectItem[string]{{Value: "b", Label: "B", Icon: anIcon}}})
	}))
	if strings.Contains(p.Body, "M0 0") || strings.Contains(p.CSS, "tela-rich") {
		t.Errorf("an icon outside of its option:\n%s", p.Body)
	}
	// In another form it is the button it was, and needs the program.
	for _, on := range []bool{true, false} {
		p := render(t, webhtml.Options{Served: true}, "/", tela.C(func() tela.Node { return Form(kit.Checkbox{Name: "a", DefaultChecked: on}) }))
		if p.Static() || !strings.Contains(p.Body, `role="checkbox"`) || strings.Contains(p.Body, "<svg") != on || strings.Contains(p.CSS, "tela-pick") {
			t.Errorf("checked %v, needs %q:\n%s", on, p.Needs, p.Body)
		}
	}
}

// The browser changes the look: the mark is there, and the classes ask the field.
func TestChoiceLook(t *testing.T) {
	body, p := inForm(t, nil, kit.Checkbox{Name: "a"}, checkbox(aria.ToggleOptions{}, Name("b"), Class("group checked:p-1 focus-visible:p-2"), Span(Class("group-checked:p-3"))),
		Div(checkbox(aria.ToggleOptions{}, Name("c"), Class("peer")), P(Class("peer-checked:p-4 peer-focus:p-5"))), fruit("d", ""))
	for _, want := range []string{"tela-mark", "<svg", `style="--tela-width:`} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in\n%s", want, body)
		}
	}
	for _, want := range []string{
		"&:where(:has(>:checked)){padding:0.25rem}", "&:where(:has(>:focus-visible)){padding:0.5rem}",
		"&:where(.group.tela-pick:has(>:checked) *){padding:0.75rem}", "&:where(.peer.tela-pick:has(>:checked)~*){padding:1rem}",
		"&:where(.peer:is(:focus,.tela-pick:has(>:focus))~*){padding:1.25rem}", ".tela-pick>input{opacity:0}",
	} {
		if !strings.Contains(p.CSS, want) {
			t.Errorf("no %s in the CSS", want)
		}
	}
	if _, p := inForm(t, nil, Input(Name("a"))); strings.Contains(p.CSS, "tela-pick") {
		t.Error("a page without choices has their CSS")
	}
}
