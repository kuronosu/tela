package kit_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kuronosu/tela"
	checks "github.com/kuronosu/tela/form"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/telatest"
)

type orderLine struct {
	Product string
	Qty     int `json:"qty"`
}

type purchase struct {
	Customer string
	Lines    []orderLine `json:"lines"`
	Notes    string
}

func (o *purchase) Check(e *checks.Errors) {
	if o.Customer == "" {
		e.Add(&o.Customer, "no customer")
	}
	if len(o.Lines) == 0 {
		e.Add(&o.Lines, "no lines")
	}
	for i := range o.Lines {
		if l := &o.Lines[i]; strings.HasPrefix(l.Product, "bad") {
			e.Add(&l.Product, "wrong "+l.Product)
		}
		if o.Lines[i].Qty < 1 {
			e.Add(&o.Lines[i].Qty, "no qty")
		}
	}
	if o.Notes == "" {
		e.Add(&o.Notes, "no notes")
	}
}

// orderForm is the screen of the tests: a form with a list of rows.
type orderForm struct {
	*telatest.App
	f     *kit.Form[purchase]
	lines *kit.FormList[orderLine]
	form  int         // builds of the component of the form
	rows  map[int]int // and of each row, by its key
	sent  []purchase
	logs  []string
}

type orderRow struct {
	S *orderForm
	I int
}

func (r orderRow) Build() tela.Node {
	r.S.rows[r.S.lines.Key(r.I)]++
	product := r.S.lines.Field(r.I, func(l *orderLine) *string { return &l.Product })
	qty := r.S.lines.Field(r.I, func(l *orderLine) *int { return &l.Qty })
	n := r.I + 1
	return h.Div(h.Class("flex gap-2"),
		kit.Field{Label: fmt.Sprint("Product ", n), Error: product.Error(), Children: kit.Input{Bind: product}},
		kit.Field{Label: fmt.Sprint("Qty ", n), Error: qty.Error(),
			Children: kit.Select[int]{Bind: qty, Items: []kit.SelectItem[int]{{Value: 1, Label: "One"}, {Value: 2, Label: "Two"}}}},
		kit.Button{Type: "button", Text: fmt.Sprint("Remove ", n), OnClick: func() { r.S.lines.Remove(r.I) }},
		kit.Button{Type: "button", Text: fmt.Sprint("Up ", n), OnClick: func() { r.S.lines.Move(r.I, r.I-1) }})
}

func openOrder(t testing.TB, initial purchase) *orderForm {
	s := &orderForm{rows: map[int]int{}}
	s.App = telatest.MountFunc(logTB{t, &s.logs}, func() tela.Node {
		s.form++
		s.f = kit.UseForm(initial, (*purchase).Check)
		s.lines = s.f.List(func(o *purchase) *[]orderLine { return &o.Lines })
		customer := s.f.Field(func(o *purchase) *string { return &o.Customer })
		lines := s.f.Field(func(o *purchase) *[]orderLine { return &o.Lines })
		notes := s.f.Field(func(o *purchase) *string { return &o.Notes })
		return h.Form(h.Class("flex flex-col gap-2 p-4"), s.f.OnSubmit(func(o purchase) { s.sent = append(s.sent, o) }),
			kit.Field{Label: "Customer", Error: customer.Error(), Children: kit.Input{Bind: customer}},
			h.MapIndex(s.f.Get().Lines, func(i int, _ orderLine) tela.Node {
				return tela.WithKey(orderRow{s, i}, s.lines.Key(i))
			}),
			h.P(h.Text(lines.Error())),
			kit.Button{Type: "button", Text: "Add", OnClick: func() { s.lines.Add(orderLine{}) }},
			kit.Field{Label: "Notes", Error: notes.Error(), Children: kit.Input{Bind: notes}},
			kit.Button{Type: "submit", Text: "Send"})
	}, telatest.Theme(kit.Theme()), telatest.Size(700, 900))
	return s
}

func threeLines() purchase {
	return purchase{Customer: "Ana", Notes: "x", Lines: []orderLine{{"a", 1}, {"b", 1}, {"c", 1}}}
}

func (s *orderForm) products() string {
	var out []string
	for _, l := range s.f.Latest().Lines {
		out = append(out, l.Product)
	}
	return strings.Join(out, " ")
}

func (s *orderForm) keys() []int {
	var out []int
	for i := range s.f.Latest().Lines {
		out = append(out, s.lines.Key(i))
	}
	return out
}

// invalid checks which text fields have an error.
func (s *orderForm) invalid(t testing.TB, when string, want ...string) {
	t.Helper()
	t.Log(when)
	for _, name := range []string{"Customer", "Product 1", "Product 2", "Product 3", "Product 4", "Notes"} {
		if wrong := slices.Contains(want, name); wrong || s.Count(box(name)) > 0 {
			s.Expect(box(name), telatest.Invalid(wrong))
		}
	}
}

func TestFormListErrorsFollowTheRow(t *testing.T) {
	t.Parallel()
	s := openOrder(t, threeLines())
	s.Click(box("Product 2"))
	s.Press("Control+a")
	s.Type("bad")
	s.invalid(t, "typing")
	s.Press("Tab")
	s.invalid(t, "left", "Product 2")
	s.Click(button("Remove 1"))
	s.invalid(t, "removed the row before", "Product 1")
	s.Expect(box("Product 1"), telatest.HasValue("bad"))
	s.Click(button("Up 2"))
	s.invalid(t, "moved the next row before", "Product 2")
	s.Expect(box("Product 1"), telatest.HasValue("c"))
	s.Click(button("Remove 2"))
	s.invalid(t, "removed")
	s.ExpectNoText("wrong bad")
	s.Click(button("Add"))
	s.invalid(t, "added")
	if got := s.products(); got != "c " {
		t.Errorf("rows %q", got)
	}

	// The error of a row that is removed by the press that leaves it.
	s.Click(box("Product 2"))
	s.Type("bad")
	s.Click(button("Remove 2"))
	s.Click(button("Add"))
	s.invalid(t, "removed while it was left")
	if len(s.logs) != 0 {
		t.Errorf("logs %q", s.logs)
	}
}

func TestFormListSubmit(t *testing.T) {
	t.Parallel()
	s := openOrder(t, purchase{})
	s.Click(button("Send"))
	s.ExpectText("no lines")
	s.ExpectFocused(box("Customer"))
	s.Type("Ana")
	s.Click(button("Add"))
	s.ExpectNoText("no lines")
	s.ExpectText("no qty") // the user has tried to send it
	s.Click(button("Add"))
	s.lines.Field(0, func(l *orderLine) *int { return &l.Qty }).Set(1)
	s.lines.Field(1, func(l *orderLine) *orderLine { return l }).Set(orderLine{"bad", 1})
	s.Advance(0)
	s.Click(button("Send"))
	s.ExpectFocused(box("Product 2")) // Notes is wrong too, and comes later
	s.Click(button("Up 2"))
	s.lines.Field(1, func(l *orderLine) *string { return &l.Product }).Set("bad too")
	s.Advance(0)
	s.Click(button("Send"))
	s.ExpectFocused(box("Product 1"))
	s.f.Update(func(o purchase) purchase { o.Notes = "x"; return o })
	s.lines.Remove(0)
	s.lines.Field(0, func(l *orderLine) *string { return &l.Product }).Set("a")
	s.Advance(0)
	s.Click(button("Send"))
	if len(s.sent) != 1 || !slices.Equal(s.sent[0].Lines, []orderLine{{"a", 1}}) {
		t.Errorf("sent %+v", s.sent)
	}
	if len(s.logs) != 0 {
		t.Errorf("logs %q", s.logs)
	}
}

// Typing builds what reads the form, and no row.
func TestFormListBuilds(t *testing.T) {
	t.Parallel()
	s := openOrder(t, threeLines())
	if s.form != 1 {
		t.Errorf("opening it built the form %d times", s.form)
	}
	s.lines.Add(orderLine{"d", 1})
	s.lines.Remove(3)
	s.Advance(0)
	s.Click(box("Product 2"))
	was := maps.Clone(s.rows)
	s.Type("xyz")
	if !maps.Equal(s.rows, was) {
		t.Errorf("typing built the rows %v, and they were %v", s.rows, was)
	}
	// The row keeps its element, with the focus and what is typed.
	s.lines.Move(1, 0)
	s.Advance(0)
	s.ExpectFocused(box("Product 1"))
	s.Type("!")
	if got := s.products(); got != "bxyz! a c" {
		t.Errorf("rows %q", got)
	}
}

func TestFormListRefuse(t *testing.T) {
	t.Parallel()
	s := openOrder(t, threeLines())
	if err := s.f.Refuse(refusal{"lines.1.product": "taken"}); err != nil {
		t.Errorf("Refuse of a row = %v", err)
	}
	s.Advance(0)
	s.invalid(t, "refused", "Product 2")

	// The answer has the rows as they were sent.
	s.Click(button("Send"))
	s.lines.Remove(0)
	s.lines.Move(0, 1)
	s.lines.Add(orderLine{"d", 1})
	if err := s.f.Refuse(refusal{"lines.1.Product": "taken", "lines.2.Qty": "too many"}); err != nil {
		t.Errorf("Refuse of rows that moved = %v", err)
	}
	s.Advance(0)
	s.invalid(t, "refused after the rows moved", "Product 2")
	s.ExpectText("too many")
	if got := s.products(); got != "c b d" {
		t.Errorf("rows %q", got)
	}

	s.Click(button("Send"))
	s.lines.Remove(0)
	if err := s.f.Refuse(refusal{"lines.0.Product": "taken"}); err == nil {
		t.Error("Refuse lost a message of a row that is gone")
	}
	s.Advance(0)
	s.invalid(t, "refused after the row was removed")
	if err := s.f.Refuse(refusal{"lines.0.Product": "taken", "lines": "too many lines"}); err != nil {
		t.Errorf("Refuse = %v", err)
	}
	s.Advance(0)
	s.invalid(t, "refused, by the index of now", "Product 1")
	s.ExpectText("too many lines")
	s.Click(button("Add"))
	s.ExpectNoText("too many lines")
}

func TestFormListKeys(t *testing.T) {
	t.Parallel()
	s := openOrder(t, threeLines())
	resize := func(n int) func(purchase) purchase {
		return func(o purchase) purchase {
			o.Lines = slices.Grow(slices.Clone(o.Lines), n)[:n]
			return o
		}
	}
	for _, step := range []struct {
		name string
		do   func()
		want []int
	}{
		{"start", func() {}, []int{1, 2, 3}},
		{"fewer", func() { s.f.Update(resize(1)) }, []int{1}},
		{"more", func() { s.f.Update(resize(3)) }, []int{1, 4, 5}},
		{"remove", func() { s.lines.Remove(1) }, []int{1, 5}},
		{"add", func() { s.lines.Add(orderLine{}) }, []int{1, 5, 6}},
		{"move down", func() { s.lines.Move(0, 2) }, []int{5, 6, 1}},
		{"move up", func() { s.lines.Move(2, 1) }, []int{5, 1, 6}},
		{"in place", func() { s.lines.Move(1, 1) }, []int{5, 1, 6}},
		{"reset", func() { s.f.Reset(purchase{Lines: make([]orderLine, 4)}) }, []int{5, 1, 6, 7}},
		{"none", func() { s.f.Reset(purchase{}) }, nil},
		{"set whole", func() {
			s.f.Field(func(o *purchase) *[]orderLine { return &o.Lines }).Set(make([]orderLine, 2))
		}, []int{8, 9}},
		{"many at once", func() { s.lines.Remove(0); s.lines.Add(orderLine{}); s.lines.Move(1, 0) }, []int{10, 9}},
		{"outside", func() { s.lines.Remove(-1); s.lines.Remove(2); s.lines.Move(0, 2); s.lines.Move(-1, 0) }, []int{10, 9}},
	} {
		step.do()
		if got := s.keys(); !slices.Equal(got, step.want) {
			t.Errorf("%s: keys %v before the frame, want %v", step.name, got, step.want)
		}
		s.Advance(0)
		if got := s.keys(); !slices.Equal(got, step.want) {
			t.Errorf("%s: keys %v, want %v", step.name, got, step.want)
		}
	}
	if a, b := s.lines.Key(-1), s.lines.Key(2); a == b || a > 0 || b != 11 {
		t.Errorf("keys outside: %d and %d", a, b)
	}
	if len(s.logs) != 2 || !strings.Contains(s.logs[0], "FormList.Remove got the index -1 and the list has 2 rows") ||
		!strings.Contains(s.logs[1], "FormList.Move got the index 2") {
		t.Errorf("logs %q", s.logs)
	}
}

// What kept the field of a row that is gone finds nothing, and does nothing.
func TestFormListFieldOfARowThatIsGone(t *testing.T) {
	t.Parallel()
	s := openOrder(t, threeLines())
	at := func(l *orderLine) *string { return &l.Product }
	b := s.lines.Field(1, at)
	if b != s.lines.Field(1, at) {
		t.Error("two fields for one")
	}
	s.lines.Move(1, 0)
	s.Advance(0)
	if b != s.lines.Field(0, at) || b.Get() != "b" {
		t.Errorf("the field did not follow its row: %q", b.Get())
	}
	s.lines.Remove(0)
	b.Set("late")
	b.Refuse("late")
	s.Advance(0)
	b.Set("later")
	s.Advance(0)
	if b.Get() != "" || b.Error() != "" || s.products() != "a c" {
		t.Errorf("Get %q, Error %q, rows %q", b.Get(), b.Error(), s.products())
	}
	if len(s.logs) != 1 || !strings.Contains(s.logs[0], "after the row was removed") {
		t.Errorf("logs %q", s.logs)
	}
	outside := s.lines.Field(9, at)
	outside.Set("x")
	if outside.Get() != "" || s.products() != "a c" {
		t.Errorf("a field outside: %q, rows %q", outside.Get(), s.products())
	}
}

// Nothing writes in a slice that somebody else has.
func TestFormListCopies(t *testing.T) {
	t.Parallel()
	initial := threeLines()
	initial.Lines = append(make([]orderLine, 0, 8), initial.Lines...)
	s := openOrder(t, initial)
	at := func(l *orderLine) *string { return &l.Product }
	for name, do := range map[string]func(){
		"set":    func() { s.lines.Field(0, at).Set("z") },
		"add":    func() { s.lines.Add(orderLine{"d", 1}) },
		"remove": func() { s.lines.Remove(0) },
		"move":   func() { s.lines.Move(0, 1) },
	} {
		s.f.Reset(initial)
		was := s.f.Latest()
		do()
		if got := was.Lines[:4]; !slices.Equal(got, append(threeLines().Lines, orderLine{})) {
			t.Errorf("%s wrote in the values of before: %v", name, got)
		}
		now := s.f.Latest()
		if cap(now.Lines) != len(now.Lines) {
			t.Errorf("%s: an append writes in what others have", name)
		}
		s.Advance(0)
	}
}

func TestFormListOtherShapes(t *testing.T) {
	t.Parallel()
	type group struct {
		Tags  []string `json:"tags"`
		Names []string
	}
	type values struct {
		Group group `json:"group"`
		Units []struct{}
	}
	var f *kit.Form[values]
	var tags, names *kit.FormList[string]
	itself := func(s *string) *string { return s }
	app := telatest.MountFunc(t, func() tela.Node {
		f = kit.UseForm(values{Group: group{Tags: []string{"a", ""}}}, func(v *values, e *checks.Errors) {
			for i := range v.Group.Tags {
				if v.Group.Tags[i] == "" {
					e.Add(&v.Group.Tags[i], "empty tag")
				}
			}
		})
		tags = f.List(func(v *values) *[]string { return &v.Group.Tags })
		names = f.List(func(v *values) *[]string { return &v.Group.Names })
		return h.Form(f.OnSubmit(func(values) {}),
			h.MapIndex(f.Get().Group.Tags, func(i int, _ string) tela.Node {
				tag := tags.Field(i, itself)
				return h.Div(h.Key(tags.Key(i)), kit.Field{Label: fmt.Sprint("Tag ", i), Error: tag.Error(), Children: kit.Input{Bind: tag}})
			}),
			kit.Button{Type: "submit", Text: "Send"})
	}, telatest.Theme(kit.Theme()))
	app.Click(button("Send"))
	app.ExpectFocused(box("Tag 1"))
	app.Type("b")
	app.ExpectNoText("empty tag")
	names.Add("n")
	tags.Move(0, 1)
	if got := f.Latest().Group; !slices.Equal(got.Tags, []string{"b", "a"}) || !slices.Equal(got.Names, []string{"n"}) {
		t.Errorf("values %+v", got)
	}
	if err := f.Refuse(refusal{"group.tags.0": "taken"}); err != nil {
		t.Errorf("Refuse = %v", err)
	}
	app.Advance(0)
	app.Expect(box("Tag 0"), telatest.Invalid(true))

	for name, c := range map[string]struct {
		do   func()
		want string
	}{
		"no size":  {func() { f.List(func(v *values) *[]struct{} { return &v.Units }) }, "no size"},
		"outside":  {func() { f.List(func(*values) *[]string { return new([]string) }) }, "not inside the"},
		"element":  {func() { f.Field(func(v *values) *string { return &v.Group.Tags[0] }) }, "use Form.List"},
		"of a row": {func() { tags.Field(0, func(*string) *string { return new(string) }) }, "FormList.Field"},
	} {
		func() {
			defer func() {
				if got := fmt.Sprint(recover()); !strings.Contains(got, c.want) {
					t.Errorf("%s: panic %q", name, got)
				}
			}()
			c.do()
		}()
	}
}

// Rows change on other goroutines while the screen builds.
func TestFormListFromGoroutines(t *testing.T) {
	t.Parallel()
	s := openOrder(t, threeLines())
	at := func(l *orderLine) *string { return &l.Product }
	first := s.lines.Field(0, at)
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for range 8 {
				first.Set(fmt.Sprint("bad", i))
				s.lines.Add(orderLine{"new", 1})
				s.lines.Move(1, 2)
				s.lines.Remove(3)
				s.lines.Field(1, at).Set("x")
				_ = s.f.Latest().Lines[0].Product
			}
		})
	}
	for range 10 {
		s.Advance(0)
	}
	wg.Wait()
	s.Advance(0)
	keys := s.keys()
	slices.Sort(keys)
	if len(keys) != 3 || len(slices.Compact(keys)) != 3 || !strings.HasPrefix(first.Get(), "bad") {
		t.Errorf("keys %v, first %q, rows %q", keys, first.Get(), s.products())
	}
}
