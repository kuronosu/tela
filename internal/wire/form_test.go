package wire

import (
	"errors"
	"iter"
	"maps"
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestForm(t *testing.T) {
	type Email string
	type Base struct{ Ref string }
	type req struct {
		Base
		Email Email `json:"email"`
		Text  string
		Age   int8
		N     uint
		Price float64
		Rate  float32
		Yes   bool
		Not   string `json:"-"`
	}
	f, err := FormOf(reflect.TypeFor[req](), nil)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Has("email") || !f.Has("text") || !f.Has("ref") || f.Has("Not") || f.Has("") {
		t.Error("the names of the form are not those of the JSON")
	}
	pairs := func(kv ...string) iter.Seq2[string, string] {
		return func(yield func(string, string) bool) {
			for p := range slices.Chunk(kv, 2) {
				if !yield(p[0], p[1]) {
					return
				}
			}
		}
	}
	for _, c := range []struct {
		in    []string
		want  req
		wrong map[string]string
	}{
		{nil, req{}, nil},
		{[]string{"email", "a@b.c", "text", "\"<é>\\\n\u2028\x00\xff", "age", " -128 ", "n", "+7", "price", "1e30", "rate", "0.1", "yes", "on", "ref", "r"},
			req{Base: Base{"r"}, Email: "a@b.c", Text: "\"<é>\\\n\u2028\x00\ufffd", Age: -128, N: 7, Price: 1e30, Rate: 0.1, Yes: true}, nil},
		{[]string{"age", "", "price", " ", "yes", "", "n", ""}, req{}, nil},
		{[]string{"yes", "0", "Text", "first", "text", "second", "Not", "x", "other", "y"}, req{Text: "first"}, nil},
		{[]string{"age", "128", "n", "-1", "price", "1,5", "rate", "1e39", "yes", "maybe"}, req{},
			map[string]string{"age": "is too large", "n": "is less than zero", "price": "is not a number", "rate": "is too large", "yes": "is not true or false"}},
		{[]string{"age", "1.5", "price", "NaN", "rate", "-Inf", "n", "0x1"}, req{},
			map[string]string{"age": "is not a whole number", "price": "is not a number", "rate": "is not a number", "n": "is not a whole number"}},
	} {
		b, wrong := f.Encode(pairs(c.in...))
		if !maps.Equal(wrong, c.wrong) {
			t.Errorf("%q: %v is wrong, want %v", c.in, wrong, c.wrong)
		}
		var got req
		if err := Unmarshal(b, &got); err != nil {
			t.Errorf("%q: %s: %v", c.in, b, err)
		} else if got != c.want {
			t.Errorf("%q: %+v, want %+v", c.in, got, c.want)
		}
	}
}

// A pointer to a number is nil without a text, which is not 0.
func TestFormOptional(t *testing.T) {
	type req struct {
		Age  *int     `json:"age"`
		Rate *float32 `json:"rate"`
	}
	f, err := FormOf(reflect.TypeFor[req](), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ age, rate, want, wrong string }{
		{"", " ", "{}", ""},
		{"0", "0.5", `{"age":0,"rate":0.5}`, ""},
		{"x", "", "{}", "is not a whole number"},
	} {
		b, wrong := f.Encode(maps.All(map[string]string{"age": c.age, "rate": c.rate}))
		var got, want req
		if err := errors.Join(Unmarshal(b, &got), Unmarshal([]byte(c.want), &want)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) || wrong["age"] != c.wrong {
			t.Errorf("age %q, rate %q: %s, %v; want %s, %q", c.age, c.rate, b, wrong, c.want, c.wrong)
		}
	}
}

func TestFormOf(t *testing.T) {
	for _, c := range []struct {
		t    reflect.Type
		want string
	}{
		{reflect.TypeFor[struct{}](), ""},
		{reflect.TypeFor[string](), "string is not a struct with a field for each one of the form"},
		{reflect.TypeFor[time.Time](), "time.Time is not a struct with a field for each one of the form"},
		{reflect.TypeFor[struct{ Tags }](), "struct { wire.Tags }.List is a []string, and a form has only strings, numbers, pointers to numbers, bools and files (wire.Tags)"},
		{reflect.TypeFor[struct{ At time.Time }](), "struct { At time.Time }.At is a time.Time, and a form has only strings, numbers, pointers to numbers, bools and files (wire.Tags)"},
		{reflect.TypeFor[struct{ S *string }](), "struct { S *string }.S is a *string, and a form has only strings, numbers, pointers to numbers, bools and files (wire.Tags)"},
	} {
		got := ""
		if _, err := FormOf(c.t, reflect.TypeFor[Tags]()); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%v: %q, want %q", c.t, got, c.want)
		}
	}
}

type Tags struct{ List []string }

// Put sets a file, in an embedded struct too, and Encode takes no text for one.
func TestFormFile(t *testing.T) {
	type file struct{ name string }
	type Base struct{ Photo file }
	type req struct {
		*Base
		Text string
	}
	f, err := FormOf(reflect.TypeFor[req](), reflect.TypeFor[file]())
	if err != nil {
		t.Fatal(err)
	}
	if !f.Files() || !f.IsFile("photo") || f.IsFile("text") || f.IsFile("other") {
		t.Error("the files of the form are not its fields of that type")
	}
	var got req
	f.Put(&got, "text", file{"x"})
	f.Put(&got, "other", file{"x"})
	if got.Base != nil || got.Text != "" {
		t.Errorf("a file for no file: %+v", got)
	}
	if f.Put(&got, "photo", file{"a.png"}); got.Base == nil || got.Photo.name != "a.png" {
		t.Errorf("got %+v", got)
	}
	if b, wrong := f.Encode(maps.All(map[string]string{"photo": "a.png"})); string(b) != "{}" || wrong["photo"] != "is not a file" {
		t.Errorf("a text for a file: %s, %v", b, wrong)
	}
	if f, err = FormOf(reflect.TypeFor[struct{ Text string }](), reflect.TypeFor[file]()); err != nil || f.Files() {
		t.Errorf("a form without files: %v", err)
	}
}
