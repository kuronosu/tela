//go:build !js

package web_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/testutil/chromium"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

type ordering struct {
	Name  string `json:"name"`
	Terms bool   `json:"terms"`
	News  bool   `json:"news"`
	Gift  bool   `json:"gift"`
	Plan  string `json:"plan"`
	Seats *int   `json:"seats"`
	Size  float64
}

var (
	formOrder  = web.Mutation[ordering, web.None]("formtest.order")
	formOrders struct {
		sync.Mutex
		got []ordering
	}
)

func order(_ context.Context, in ordering) (web.None, error) {
	formOrders.Lock()
	defer formOrders.Unlock()
	formOrders.got = append(formOrders.got, in)
	if !in.Terms {
		return web.None{}, web.Errorf(web.Invalid, "accept the terms")
	}
	return web.None{}, nil
}

// ordered returns the last request that the handler got, and forgets all.
func ordered(t *testing.T) (last string) {
	t.Helper()
	formOrders.Lock()
	defer formOrders.Unlock()
	if len(formOrders.got) == 0 {
		return "none"
	}
	in := formOrders.got[len(formOrders.got)-1]
	formOrders.got = nil
	var out []string
	for name, on := range map[string]bool{"terms": in.Terms, "news": in.News, "gift": in.Gift} {
		if on {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	out = append(out, in.Plan)
	if in.Seats != nil {
		out = append(out, string(rune('0'+*in.Seats)))
	}
	return in.Name + "|" + strings.Join(out, " ")
}

func init() { formOrder.Handle(order) }

func giftBox() tela.Node {
	box := aria.UseCheckbox(aria.ToggleOptions{})
	return Button(box.Props, Name("gift"), Class("group h-8 border checked:bg-black checked:text-white"),
		Text("As a gift "), Span(Class("invisible group-checked:visible"), Text("yes")))
}

func orderForm() tela.Node {
	order := web.UseMutation(formOrder)
	return Form(web.SubmitTo(order), Class("flex flex-col gap-4"),
		Input(Name("name"), AriaLabel("Name"), Class("h-8 border")),
		kit.Field{Label: "I accept the terms", Orientation: kit.Horizontal, Children: kit.Checkbox{Name: "terms"}},
		kit.Field{Label: "Send me news", Orientation: kit.Horizontal, Children: kit.Switch{Name: "news", DefaultChecked: true}},
		tela.C(giftBox),
		kit.Field{Label: "Plan", Children: kit.RadioGroup[string]{Name: "plan", DefaultValue: new("free"), Items: []kit.RadioItem[string]{
			{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro"}, {Value: "team", Label: "Team"}}}},
		kit.Field{Label: "Seats", Children: kit.Select[int]{Name: "seats", Placeholder: "How many", Items: []kit.SelectItem[int]{
			{Value: 1, Label: "One"}, {Value: 5, Label: "Five"}, {Value: 9, Label: "Nine", Group: "Many"}}}},
		If(order.Err != nil, P(ID("error"), Textf("Sorry: %v", order.Err))),
		If(order.IsSuccess, P(ID("done"), Text("Ordered"))),
		kit.Button{Type: "submit", Text: "Order"})
}

func orderApp() tela.App {
	theme := kit.Theme()
	return tela.App{Title: "Order", Theme: &theme, RootClass: "bg-white p-4", Root: router.Router{Children: router.Routes(
		router.Route{Path: "/", Element: tela.C(orderForm)},
		router.Route{Path: "/followed", Element: tela.C(func() tela.Node {
			on := tela.UseValue(false)
			return Form(web.SubmitTo(web.UseMutation(formOrder)), kit.Checkbox{Name: "terms", Checked: new(on.Get()), OnCheckedChange: on.Set})
		})},
	)}}
}

func TestFormChoices(t *testing.T) {
	h := web.Handler(web.Pages(orderApp()))
	telatest.OpenPage(t, h, "/").ExpectNoProgram()
	if p := telatest.OpenPage(t, h, "/followed"); len(p.Needs) != 1 || !strings.Contains(p.Needs[0], "a checkbox whose value the app has or follows") {
		t.Errorf("a controlled checkbox: %q", p.Needs)
	}
	ordered(t)
	key := formKey(t, h, "/", "formtest.order", 0)
	for _, c := range []struct {
		fields string
		status int
		want   string
	}{
		{"&name=a&terms=on&news=on&gift=on&plan=pro&seats=9", 303, "a|gift news terms pro 9"},
		{"&name=b&terms=true&plan=free", 303, "b|terms free"},
		{"&name=c&news=on", 400, "c|news "}, // nothing of the others
		// Not one of its type: an error before the handler.
		{"&terms=maybe", 400, "none"},
		{"&terms=on&seats=many", 400, "none"},
		{"&terms=on&seats=1.5", 400, "none"},
	} {
		w := sendForm(h, "/", key+c.fields)
		if got := ordered(t); w.Code != c.status || got != c.want {
			t.Errorf("%s: %d and the handler got %q, want %d and %q", c.fields, w.Code, got, c.status, c.want)
		}
	}
	// Again with what was chosen.
	s := sendForm(h, "/", key+"&gift=on&plan=team&seats=5").Body.String()
	for want, there := range map[string]bool{
		"Sorry: accept the terms":                               true,
		`<input type="checkbox" checked name="gift"`:            true,
		`<input type="checkbox" checked name="news"`:            false,
		`<input type="checkbox" checked name="terms"`:           false,
		`<input type="radio" value="team" checked name="plan"`:  true,
		`<input type="radio" value="free" checked name="plan"`:  false,
		`<option value="5" selected>Five</option>`:              true,
		`<option value="" selected disabled hidden>How many</o`: false,
	} {
		if strings.Contains(s, want) != there {
			t.Errorf("%s: want it %v in\n%s", want, there, brief(s))
		}
	}
}

// A running program sends the same fields as the browser.
func TestFormChoicesInTheApp(t *testing.T) {
	var got []ordering
	in := orderApp()
	in.Root = web.WithFakes(in.Root, formOrder.Fake(func(_ context.Context, in ordering) (web.None, error) {
		got = append(got, in)
		if !in.Terms {
			return web.None{}, web.Errorf(web.Invalid, "accept the terms")
		}
		return web.None{}, nil
	}))
	app := telatest.MountApp(t, in)
	send := func(want ordering, seats int) {
		t.Helper()
		app.Click(telatest.ByRole("button", "Order"))
		if len(got) != 1 {
			t.Fatalf("the handler got %d requests", len(got))
		}
		in := got[0]
		if n := in.Seats; (n == nil) != (seats == 0) || n != nil && *n != seats {
			t.Errorf("seats %v, want %d", n, seats)
		}
		if in.Seats = nil; in != want {
			t.Errorf("the handler got %+v, want %+v", in, want)
		}
		got = nil
	}
	send(ordering{News: true, Plan: "free"}, 0)
	app.ExpectText("Sorry: accept the terms")
	app.Click(telatest.ByRole("checkbox", "I accept the terms"))
	app.Click(telatest.ByRole("switch", "Send me news"))
	app.Click(telatest.ByRole("checkbox", "As a gift"))
	app.Click(telatest.ByRole("radio", "Team"))
	app.Click(telatest.ByText("How many"))
	app.Click(telatest.ByRole("option", "Nine"))
	send(ordering{Terms: true, Gift: true, Plan: "team"}, 9)
	app.ExpectText("Ordered")
	// It worked: the form is as it was.
	send(ordering{News: true, Plan: "free"}, 0)
}

// A browser without JavaScript, by the keyboard and by the pointer.
func TestFormChoicesInChromium(t *testing.T) {
	if os.Getenv("TELA_CHROMIUM") != "1" {
		t.Skip("set TELA_CHROMIUM=1 to run it in Chromium")
	}
	s := httptest.NewServer(web.Handler(web.Pages(orderApp())))
	defer s.Close()
	p := chromium.Launch(t, chromium.Options{})
	p.Call("Emulation.setScriptExecutionDisabled", map[string]any{"value": true}, nil)
	fields := func(want string) {
		t.Helper()
		var got string
		p.Eval(`[...document.querySelectorAll("form :checked")].map(el => el.name || el.textContent).join() + "|" +
			document.querySelector("[name=plan]:checked")?.value + "|" + (document.activeElement.name ?? "")`, &got)
		if got != want {
			t.Errorf("the form has %q, want %q", got, want)
		}
	}
	// looks waits for the mark of a checkbox and its focus ring, which comes with a
	// transition.
	looks := func(name string, checked bool) {
		t.Helper()
		p.Wait(fmt.Sprintf(`(() => {
			const box = document.querySelector("[name=%s]").parentNode;
			return getComputedStyle(box.lastElementChild).visibility == "%s" && getComputedStyle(box).boxShadow.includes("0px 0px 0px 3px");
		})()`, name, map[bool]string{false: "hidden", true: "visible"}[checked]), 5*time.Second)
	}
	at := func(js string) {
		t.Helper()
		var c [2]float64
		p.Eval(`(() => { const r = `+js+`.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2] })()`, &c)
		p.Click(c[0], c[1])
	}
	label := func(text string) string {
		return `[...document.querySelectorAll("label")].find(l => l.textContent == "` + text + `")`
	}
	ordered(t)
	p.Open(s.URL + "/")

	// The keyboard.
	at(`document.querySelector("[name=name]")`)
	p.Type("ana")
	p.Press(chromium.Tab, 0)
	fields("news,plan,How many|free|terms")
	looks("terms", false)
	p.Type(" ")
	looks("terms", true)
	p.Press(chromium.Tab, 0)
	p.Type(" ")
	fields("terms,plan,How many|free|news")
	p.Press(chromium.Tab, 0)
	p.Type(" ")
	fields("terms,gift,plan,How many|free|gift")
	p.Press(chromium.Tab, 0)
	p.Press(chromium.KeyInfo{Key: "ArrowDown", Code: "ArrowDown", VK: 40}, 0)
	p.Press(chromium.Tab, 0)
	p.Type("F") // a select takes the first letters
	fields("terms,gift,plan,Five|pro|seats")
	shot(t, p, "order_keyboard.png")
	p.Press(chromium.Tab, 0)
	p.Press(chromium.Enter, 0)
	p.Wait(`document.querySelector("[name=name]")?.value == "" && !document.getElementById("error")`, 10*time.Second)
	if got := ordered(t); got != "ana|gift terms pro 5" {
		t.Errorf("sent by the keyboard: %q", got)
	}

	// The pointer, with an error first.
	at(label("Send me news"))
	at(label("Team"))
	at(`document.querySelector("[name=gift]")`)
	at(`document.querySelector("[type=submit]")`)
	p.Wait(`document.getElementById("error")?.textContent == "Sorry: accept the terms"`, 10*time.Second)
	if got := ordered(t); got != "|gift team" {
		t.Errorf("sent without the terms: %q", got)
	}
	fields("gift,plan,How many|team|")
	shot(t, p, "order_error.png")
	at(label("I accept the terms"))
	p.Press(chromium.Enter, 0) // on the checkbox
	p.Wait(`document.querySelector("[name=terms]") && !document.getElementById("error")`, 10*time.Second)
	if got := ordered(t); got != "|gift terms team" {
		t.Errorf("sent after the error: %q", got)
	}

	// What a screen reader has.
	var said []string
	for _, n := range p.AXTree() {
		switch n.Role {
		case "checkbox", "switch", "radio", "combobox", "radiogroup":
			if n.Props["checked"] == "true" {
				n.Name += " on"
			}
			said = append(said, n.Role+" "+n.Name)
		}
	}
	slices.Sort(said)
	if got, want := strings.Join(said, ", "), "checkbox As a gift, checkbox I accept the terms, combobox Seats, radio Free on, radio Pro, radio Team, radiogroup Plan, switch Send me news on"; got != want {
		t.Errorf("announced as\n%s\nand not\n%s", got, want)
	}
	if e := p.Errors(); len(e) > 0 {
		t.Errorf("errors: %q", e)
	}
}

// shot keeps a picture of the page in the folder TELA_CHROMIUM_DUMP, if any.
func shot(t *testing.T, p *chromium.Page, name string) {
	t.Helper()
	if dir := os.Getenv("TELA_CHROMIUM_DUMP"); dir != "" {
		if err := os.WriteFile(dir+"/"+name, p.Screenshot(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
