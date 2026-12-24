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

type account struct {
	base
	Email   string  `json:"email,omitempty"`
	Age     int     `json:"-"`
	Address address `json:"address"`
	Phones  [2]string
	Tags    []string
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

func TestAddressOutside(t *testing.T) {
	other := account{}
	for name, add := range map[string]func(*account, *form.Errors){
		"another": func(_ *account, e *form.Errors) { e.Add(&other.Email, "x") },
		"nil":     func(_ *account, e *form.Errors) { e.Add((*string)(nil), "x") },
		"element": func(a *account, e *form.Errors) { e.Add(&a.Tags[0], "x") },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if s := fmt.Sprint(recover()); !strings.Contains(s, "not in the form_test.account being checked") {
					t.Errorf("panic %q", s)
				}
			}()
			form.Check(&account{Tags: []string{"a"}}, add)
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
