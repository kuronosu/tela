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
		notes := s.f.Field(func(o *purchase) *string { return &o.Notes })
		var rows []tela.Node
		for i := range s.lines.Len() {
			rows = append(rows, tela.WithKey(orderRow{s, i}, s.lines.Key(i)))
		}
		return h.Form(h.Class("flex flex-col gap-2 p-4"), s.f.OnSubmit(func(o purchase) { s.sent = append(s.sent, o) }),
			kit.Field{Label: "Customer", Error: customer.Error(), Children: kit.Input{Bind: customer}},
			h.Nodes(rows),
			h.P(h.Text(s.lines.Error())),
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
	s.Press("ControlOrMeta+a")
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

// A list is checked with its rows, and leaves the rest of the form alone.
func TestFormListValidate(t *testing.T) {
	t.Parallel()
	s := openOrder(t, purchase{Lines: []orderLine{{"a", 1}, {"bad", 1}}})
	if s.f.Validate(s.lines) {
		t.Error("a row is wrong, and Validate says that the list is right")
	}
	s.Advance(0)
	s.invalid(t, "the list", "Product 2")
	product := s.lines.Field(1, func(l *orderLine) *string { return &l.Product })
	product.Set("b")
	if !s.f.Validate(s.lines, product) || s.f.Validate(s.lines, s.f.Field(func(o *purchase) *string { return &o.Notes })) {
		t.Error("the list is right now, and the notes are not")
	}
	s.Advance(0)
	s.invalid(t, "the list and the notes", "Notes")
	s.lines.Remove(1)
	if !s.f.Validate(product) {
		t.Error("a field of a row that is gone is wrong")
	}
	defer func() {
		if r := fmt.Sprint(recover()); !strings.Contains(r, "another Form") {
			t.Errorf("a field of another form: panic %q", r)
		}
	}()
	s.f.Validate(openOrder(t, purchase{}).lines)
}

// Typing builds neither the component that has the rows nor any of them.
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
	was, form := maps.Clone(s.rows), s.form
	s.Type("xyz")
	if !maps.Equal(s.rows, was) || s.form != form {
		t.Errorf("typing built the form %d times and the rows %v, which were %v", s.form-form, s.rows, was)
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
	if a, b := s.lines.Error(), s.f.Field(func(o *purchase) *[]orderLine { return &o.Lines }).Error(); a != "too many lines" || a != b {
		t.Errorf("the error of the list is %q, and that of its field %q", a, b)
	}
	s.lines.Remove(7) // it changes nothing
	s.Advance(0)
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

type albumNote struct {
	Text string   `json:"text"`
	Tags []string `json:"tags"`
}

type albumTrack struct {
	Name  string      `json:"name"`
	Notes []albumNote `json:"notes"`
}

type album struct {
	Tracks []albumTrack `json:"tracks"`
}

func (a *album) Check(e *checks.Errors) {
	for i := range a.Tracks {
		if len(a.Tracks[i].Notes) == 0 {
			e.Add(&a.Tracks[i].Notes, "no notes in "+a.Tracks[i].Name)
		}
		for j := range a.Tracks[i].Notes {
			n := &a.Tracks[i].Notes[j]
			if strings.HasPrefix(n.Text, "bad") {
				e.Add(&n.Text, "wrong "+n.Text)
			}
			for k := range n.Tags {
				if n.Tags[k] == "" {
					e.Add(&n.Tags[k], "empty tag in "+n.Text)
				}
			}
		}
	}
}

func oneAlbum() album {
	return album{Tracks: []albumTrack{
		{"a", []albumNote{{"a1", []string{"x"}}, {"a2", nil}}},
		{"b", []albumNote{{"b1", []string{"y", "z"}}, {"b2", []string{"w"}}, {"b3", nil}}},
	}}
}

func (a album) String() string {
	var b strings.Builder
	for _, t := range a.Tracks {
		b.WriteString(t.Name + "(")
		for _, n := range t.Notes {
			fmt.Fprint(&b, " ", n.Text, n.Tags)
		}
		b.WriteString(") ")
	}
	return strings.TrimSpace(b.String())
}

// albumForm is a form with a list in the rows of a list, and another in those.
type albumForm struct {
	*telatest.App
	f      *kit.Form[album]
	tracks *kit.FormList[albumTrack]
	builds int // of the rows of the first list
	sent   int
	logs   []string
}

type trackRow struct {
	S *albumForm
	I int
}

func (r trackRow) Build() tela.Node {
	r.S.builds++
	notes := r.S.notes(r.I)
	var rows []tela.Node
	for j := range notes.Len() {
		text := notes.Field(j, noteText)
		rows = append(rows, h.Div(h.Key(notes.Key(j)),
			kit.Field{Label: fmt.Sprintf("Note %d.%d", r.I, j), Error: text.Error(), Children: kit.Input{Bind: text}}))
		tags := notes.List(j, noteTags)
		for k := range tags.Len() {
			tag := tags.Field(k, func(s *string) *string { return s })
			rows = append(rows, h.Div(h.Key([2]int{notes.Key(j), tags.Key(k)}),
				kit.Field{Label: fmt.Sprintf("Tag %d.%d.%d", r.I, j, k), Error: tag.Error(), Children: kit.Input{Bind: tag}}))
		}
	}
	return h.Div(h.Nodes(rows), h.P(h.Text(notes.Error())))
}

func trackNotes(t *albumTrack) *[]albumNote { return &t.Notes }
func noteText(n *albumNote) *string         { return &n.Text }
func noteTags(n *albumNote) *[]string       { return &n.Tags }

func (s *albumForm) notes(i int) *kit.FormList[albumNote] { return s.tracks.List(i, trackNotes) }

func openAlbum(t testing.TB) *albumForm {
	s := &albumForm{}
	s.App = telatest.MountFunc(logTB{t, &s.logs}, func() tela.Node {
		s.f = kit.UseForm(oneAlbum(), (*album).Check)
		s.tracks = s.f.List(func(a *album) *[]albumTrack { return &a.Tracks })
		var rows []tela.Node
		for i := range s.tracks.Len() {
			rows = append(rows, tela.WithKey(trackRow{s, i}, s.tracks.Key(i)))
		}
		return h.Form(h.Class("p-4"), s.f.OnSubmit(func(album) { s.sent++ }),
			h.Nodes(rows), kit.Button{Type: "submit", Text: "Send"})
	}, telatest.Theme(kit.Theme()), telatest.Size(500, 1200))
	return s
}

// is checks the values, and that the screen shows them.
func (s *albumForm) is(t testing.TB, when, want string) {
	t.Helper()
	s.Advance(0)
	if got := s.f.Latest().String(); got != want {
		t.Errorf("%s: %s, want %s", when, got, want)
	}
	notes := 0
	for i, track := range s.f.Latest().Tracks {
		for j, n := range track.Notes {
			notes++
			s.Expect(box(fmt.Sprintf("Note %d.%d", i, j)), telatest.HasValue(n.Text))
			for k, tag := range n.Tags {
				notes++
				s.Expect(box(fmt.Sprintf("Tag %d.%d.%d", i, j, k)), telatest.HasValue(tag))
			}
		}
	}
	if got := s.Count(box("")); got != notes {
		t.Errorf("%s: %d controls on the screen, want %d", when, got, notes)
	}
}

func TestFormListInAList(t *testing.T) {
	t.Parallel()
	s := openAlbum(t)
	s.is(t, "open", "a( a1[x] a2[]) b( b1[y z] b2[w] b3[])")
	builds := s.builds
	s.Click(box("Note 1.0"))
	s.Press("ControlOrMeta+a")
	s.Type("bad")
	if s.builds != builds {
		t.Errorf("typing built the rows %d times", s.builds-builds)
	}
	s.Press("Tab")
	s.Expect(box("Note 1.0"), telatest.Invalid(true))

	b := s.notes(1)
	b.Move(0, 2)
	s.tracks.Move(1, 0)
	s.is(t, "moved", "b( b2[w] b3[] bad[y z]) a( a1[x] a2[])")
	s.Expect(box("Note 0.2"), telatest.Invalid(true))
	if b != s.notes(0) || b.Len() != 3 {
		t.Error("the list did not follow its row")
	}
	b.List(2, noteTags).Add("")
	b.List(2, noteTags).Remove(0)
	b.List(0, noteTags).Add("v")
	s.notes(1).Add(albumNote{Text: "a3"})
	s.is(t, "changed below", "b( b2[w v] b3[] bad[z ]) a( a1[x] a2[] a3[])")
	s.Click(button("Send"))
	s.ExpectFocused(box("Note 0.2"))
	s.ExpectText("empty tag in bad")
	b.Remove(2)
	s.is(t, "removed below", "b( b2[w v] b3[]) a( a1[x] a2[] a3[])")
	s.ExpectNoText("wrong bad")
	s.ExpectNoText("empty tag")

	// The error of a list below, and what goes with a row.
	b.Remove(0)
	b.Remove(0)
	s.is(t, "emptied", "b() a( a1[x] a2[] a3[])")
	s.ExpectText("no notes in b")
	b.Add(albumNote{Text: "bad"})
	s.is(t, "filled", "b( bad[]) a( a1[x] a2[] a3[])")
	s.ExpectNoText("no notes in b")
	s.ExpectText("wrong bad")
	tags := b.List(0, noteTags)
	s.tracks.Remove(0)
	s.is(t, "removed above", "a( a1[x] a2[] a3[])")
	s.ExpectNoText("wrong bad")
	if len(s.logs) != 0 {
		t.Errorf("logs %q", s.logs)
	}
	if b.Len() != 0 || tags.Len() != 0 || b.Error() != "" {
		t.Errorf("a list of a row that is gone has %d rows and %d below, and the error %q", b.Len(), tags.Len(), b.Error())
	}
	b.Add(albumNote{})
	tags.Add("x")
	tags.Remove(0)
	tags.Move(0, 0)
	b.Field(0, noteText).Set("x")
	b.List(0, noteTags).Add("x")
	if b.Key(0) == b.Key(1) {
		t.Error("two rows with a key")
	}
	s.is(t, "changed when it was gone", "a( a1[x] a2[] a3[])")
	if len(s.logs) != 1 || !strings.Contains(s.logs[0], "after the row was removed") {
		t.Errorf("logs %q", s.logs)
	}
}

func TestFormListInAListRefuse(t *testing.T) {
	t.Parallel()
	s := openAlbum(t)
	s.Click(button("Send"))
	if s.sent != 1 {
		t.Fatalf("sent %d times", s.sent)
	}
	s.tracks.Move(1, 0)
	s.notes(0).Move(0, 1)
	s.notes(0).List(1, noteTags).Move(1, 0)
	if err := s.f.Refuse(refusal{"tracks.1.notes.0.tags.1": "taken tag", "tracks.1.Notes.2.Text": "taken text", "tracks.0.notes": "few notes"}); err != nil {
		t.Errorf("Refuse = %v", err)
	}
	s.is(t, "moved after it was sent", "b( b2[w] b1[z y] b3[]) a( a1[x] a2[])")
	s.ExpectText("few notes")
	for name, wrong := range map[string]bool{"Tag 0.1.0": true, "Tag 0.1.1": false, "Note 0.2": true, "Note 0.1": false} {
		s.Expect(box(name), telatest.Invalid(wrong))
	}
	s.notes(1).Remove(0)
	s.Advance(0)
	s.ExpectNoText("few notes")

	s.Click(button("Send"))
	s.tracks.Remove(0)
	if err := s.f.Refuse(refusal{"tracks.0.notes.0.text": "taken"}); err == nil {
		t.Error("Refuse lost a message of a row that went with the one that had it")
	}
	s.Advance(0)
	s.ExpectNoText("taken")
	if len(s.logs) != 0 {
		t.Errorf("logs %q", s.logs)
	}
}

func TestFormListInAListKeys(t *testing.T) {
	t.Parallel()
	s := openAlbum(t)
	keys := func() string {
		var b strings.Builder
		for i := range s.tracks.Len() {
			fmt.Fprint(&b, s.tracks.Key(i), "(")
			for j := range s.notes(i).Len() {
				fmt.Fprint(&b, " ", s.notes(i).Key(j))
			}
			b.WriteString(") ")
		}
		return strings.TrimSpace(b.String())
	}
	resize := func(sizes ...int) func(album) album {
		return func(album) album {
			var out album
			for _, n := range sizes {
				out.Tracks = append(out.Tracks, albumTrack{Notes: make([]albumNote, n)})
			}
			return out
		}
	}
	for _, step := range []struct {
		name string
		do   func()
		want string
	}{
		{"start", func() {}, "1( 1 2) 2( 1 2 3)"},
		{"remove below", func() { s.notes(1).Remove(0) }, "1( 1 2) 2( 2 3)"},
		{"add below", func() { s.notes(1).Add(albumNote{}) }, "1( 1 2) 2( 2 3 4)"},
		{"by index, at both", func() { s.f.Update(resize(3, 1, 2)) }, "1( 1 2 3) 2( 2) 3( 1 2)"},
		{"fewer and more", func() { s.f.Reset(resize(1, 2)(album{})) }, "1( 1) 2( 2 5)"},
		{"the whole row", func() {
			s.tracks.Field(0, func(t *albumTrack) *albumTrack { return t }).Set(albumTrack{Notes: make([]albumNote, 2)})
		}, "1( 1 4) 2( 2 5)"},
		{"remove above", func() { s.tracks.Remove(0) }, "2( 2 5)"},
		{"add above", func() { s.tracks.Add(albumTrack{Notes: make([]albumNote, 1)}) }, "2( 2 5) 4( 1)"},
		{"none", func() { s.f.Reset(album{}) }, ""},
		{"again", func() { s.f.Reset(resize(1)(album{})) }, "5( 1)"},
	} {
		step.do()
		if got := keys(); got != step.want {
			t.Errorf("%s: keys %s before the frame, want %s", step.name, got, step.want)
		}
		s.Advance(0)
		if got := keys(); got != step.want {
			t.Errorf("%s: keys %s, want %s", step.name, got, step.want)
		}
	}
	if len(s.logs) != 0 {
		t.Errorf("logs %q", s.logs)
	}
}

func TestFormListInAListCopies(t *testing.T) {
	t.Parallel()
	s := openAlbum(t)
	want := oneAlbum().String()
	for name, do := range map[string]func(){
		"set":       func() { s.notes(1).Field(0, noteText).Set("z") },
		"set below": func() { s.notes(1).List(0, noteTags).Field(0, func(s *string) *string { return s }).Set("!") },
		"add":       func() { s.notes(1).Add(albumNote{Text: "z"}) },
		"remove":    func() { s.notes(1).List(0, noteTags).Remove(0) },
		"move":      func() { s.notes(1).Move(0, 1) },
	} {
		s.f.Reset(oneAlbum())
		was := s.f.Latest()
		do()
		if got := was.String(); got != want {
			t.Errorf("%s wrote in the values of before: %s", name, got)
		}
		if got := s.f.Latest().String(); got == want {
			t.Errorf("%s did nothing", name)
		}
		s.Advance(0)
	}
}

// A list that the screen finds while a change is queued shows that change.
func TestFormListFoundLate(t *testing.T) {
	t.Parallel()
	var f *kit.Form[purchase]
	var open tela.Setter[bool]
	list := func() tela.Node {
		f.Update(func(o purchase) purchase {
			if len(o.Lines) == 3 {
				o.Lines = append(slices.Clone(o.Lines), orderLine{"d", 1})
			}
			return o
		})
		return h.Textf("%d rows", f.List(func(o *purchase) *[]orderLine { return &o.Lines }).Len())
	}
	app := telatest.MountFunc(t, func() tela.Node {
		f = kit.UseForm(threeLines(), nil)
		var on bool
		on, open = tela.UseState(false)
		return h.Div(h.If(on, tela.C(list)))
	}, telatest.Theme(kit.Theme()))
	open.Set(true)
	app.Advance(0)
	app.ExpectText("4 rows")
}

// Rows of rows change on other goroutines while the screen builds.
func TestFormListInAListFromGoroutines(t *testing.T) {
	t.Parallel()
	s := openAlbum(t)
	first, below := s.notes(0), s.notes(0).Field(0, noteText)
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for range 8 {
				below.Set(fmt.Sprint("bad", i))
				first.Add(albumNote{Text: "new", Tags: []string{""}})
				first.List(1, noteTags).Add("x")
				first.Remove(2)
				s.tracks.Add(albumTrack{Name: "c"})
				s.tracks.Move(1, 2)
				s.tracks.Remove(2)
				_ = s.f.Latest().String()
			}
		})
	}
	for range 10 {
		s.Advance(0)
	}
	wg.Wait()
	s.is(t, "after them", s.f.Latest().String())
	if first.Len() != 2 || s.tracks.Len() != 2 || !strings.HasPrefix(below.Get(), "bad") {
		t.Errorf("rows %d and %d, first %q", s.tracks.Len(), first.Len(), below.Get())
	}
}
