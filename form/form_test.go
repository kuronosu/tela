package form_test

import (
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/kuronosu/tela/form"
)

type address struct{ City, Zip string }

type base struct{ ID string }

type line struct {
	Product string
	Qty     int `json:"qty"`
	Notes   []string
}

type account struct {
	base
	Email   string  `json:"email,omitempty"`
	Age     int     `json:"-"`
	Address address `json:"address"`
	Phones  [2]string
	Tags    []string
	Lines   []line `json:"lines"`
	Work    struct {
		Places []address
		Weeks  [2][]line
	}
	Marks  []struct{}
	ByName map[string][]int
	Next   *account
}

func TestErrors(t *testing.T) {
	a := account{Tags: []string{"x"}}
	e := form.Check(&a, func(a *account, e *form.Errors) {
		e.Add(&a.ID, "id")
		e.Add(&a.Email, "")
		e.Add(&a.Email, "first")
		e.Add(&a.Email, "second")
		e.Add(&a.Age, "age")
		e.Add(&a.Address.City, "city")
		e.Add(&a.Address, "address")
		e.Add(&a.Phones[1], "phone")
		e.Add(&a.Tags, "tags")
	})
	want := map[string]string{"ID": "id", "email": "first", "Age": "age", "address": "address",
		"address.City": "city", "Phones.1": "phone", "Tags": "tags"}
	if got := e.Fields(); !maps.Equal(got, want) {
		t.Errorf("Fields\n%v, want\n%v", got, want)
	}
	if e.Len() != len(want) || e.Of(&a.Email) != "first" || e.Of(&a.Address.City) != "city" || e.Of(&a.Address.Zip) != "" {
		t.Errorf("Len %d, Of %q %q %q", e.Len(), e.Of(&a.Email), e.Of(&a.Address.City), e.Of(&a.Address.Zip))
	}
	if e := form.Check(&a, nil); e.Len() != 0 || e.Fields() != nil {
		t.Errorf("with no check: %v", e.Fields())
	}
}

func TestErrorsOfElements(t *testing.T) {
	a := account{Tags: []string{"x", "y"}, Lines: make([]line, 3)}
	a.Lines[1].Notes = []string{"n"}
	a.Lines[2].Notes = []string{"m", "n"}
	a.Work.Places = make([]address, 1)
	a.Work.Weeks[1] = make([]line, 2)
	e := form.Check(&a, func(a *account, e *form.Errors) {
		e.Add(&a.Tags[1], "tag")
		e.Add(&a.Lines, "lines")
		e.Add(&a.Lines[0], "the first line")
		e.Add(&a.Lines[0].Product, "its first field")
		e.Add(&a.Lines[2].Qty, "qty")
		e.Add(&a.Lines[2].Qty, "again")
		e.Add(&a.Lines[2].Notes[1], "note")
		e.Add(&a.Work.Places[0].Zip, "zip")
		e.Add(&a.Work.Weeks[1][1].Qty, "week")
		e.Add(&a.Marks, "marks")
	})
	want := map[string]string{"Tags.1": "tag", "lines": "lines", "lines.0": "the first line", "lines.0.Product": "its first field",
		"lines.2.qty": "qty", "lines.2.Notes.1": "note", "Work.Places.0.Zip": "zip", "Work.Weeks.1.1.qty": "week", "Marks": "marks"}
	if got := e.Fields(); !maps.Equal(got, want) {
		t.Errorf("Fields\n%v, want\n%v", got, want)
	}
	if e.Of(&a.Lines[2].Qty) != "qty" || e.Of(&a.Lines[1].Qty) != "" || e.Of(&a.Lines[2].Notes[1]) != "note" ||
		e.Of(&a.Lines[1].Notes[0]) != "" || e.Of(&a.Work.Weeks[1][0].Qty) != "" {
		t.Errorf("Of: %q %q %q %q", e.Of(&a.Lines[2].Qty), e.Of(&a.Lines[1].Qty), e.Of(&a.Lines[2].Notes[1]), e.Of(&a.Lines[1].Notes[0]))
	}
	// The place is that of the element, not its address.
	a.Lines = append(a.Lines[:3:3], line{})
	if got := e.Of(&a.Lines[2].Qty); got != "qty" {
		t.Errorf("in a longer copy of the slice: %q", got)
	}

	// Values that are a slice themselves.
	tags := []string{"", "x"}
	e = form.Check(&tags, func(tags *[]string, e *form.Errors) { e.Add(&(*tags)[0], "empty") })
	if got := e.Fields(); !maps.Equal(got, map[string]string{"0": "empty"}) {
		t.Errorf("Fields of a slice: %v", got)
	}
}

// A field as a pointer to another type of the same memory, as (*string)(&x.Kind).
func TestErrorsOfAConvertedField(t *testing.T) {
	type kind string
	v := struct {
		Kind  kind
		Kinds []kind
	}{Kinds: []kind{""}}
	e := form.Check(&v, nil)
	e.Add((*string)(&v.Kinds[0]), "x")
	if e.Of((*string)(&v.Kind)) != "" || e.Of((*string)(&v.Kinds[0])) != "x" {
		t.Errorf("Of: %q %q", e.Of((*string)(&v.Kind)), e.Of((*string)(&v.Kinds[0])))
	}
}

func TestAddressOutside(t *testing.T) {
	other := account{}
	for name, add := range map[string]func(*account, *form.Errors){
		"another": func(_ *account, e *form.Errors) { e.Add(&other.Email, "x") },
		"nil":     func(_ *account, e *form.Errors) { e.Add((*string)(nil), "x") },
		"copy": func(a *account, e *form.Errors) {
			for _, l := range a.Lines {
				e.Add(&l.Qty, "x")
			}
		},
		"past the end": func(a *account, e *form.Errors) { e.Add(&a.Tags[:2][1], "x") },
		"map":          func(a *account, e *form.Errors) { e.Add(&a.ByName["x"][0], "x") },
		"pointer":      func(a *account, e *form.Errors) { e.Add(&a.Next.Email, "x") },
		"no size":      func(a *account, e *form.Errors) { e.Add(&a.Marks[1], "x") },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if s := fmt.Sprint(recover()); !strings.Contains(s, "not in the form_test.account being checked") {
					t.Errorf("panic %q", s)
				}
			}()
			form.Check(&account{Tags: make([]string, 1, 2), Lines: make([]line, 1), Marks: make([]struct{}, 2),
				ByName: map[string][]int{"x": {1}}, Next: &account{}}, add)
		})
	}
}

func ExampleCheck() {
	type account struct{ Password, Repeat string }
	check := func(a *account, e *form.Errors) {
		if a.Repeat != a.Password {
			e.Add(&a.Repeat, "The passwords are different.")
		}
	}
	fmt.Println(form.Check(&account{Password: "one", Repeat: "two"}, check).Fields())
	// Output: map[Repeat:The passwords are different.]
}
