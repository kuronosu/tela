package core

import (
	"strings"
	"testing"
)

type bindNote struct {
	Title string
	Tags  []string
	Meta  struct{ Stars int }
	Next  *bindNote
}

func TestValueField(t *testing.T) {
	var v *Value[bindNote]
	var title Binding[string]
	var stars Binding[int]
	parent, child := 0, 0
	show := func() Node { child++; return Text(title.Get()) }
	comp := func() Node {
		parent++
		v = UseValue(bindNote{Title: "a", Tags: []string{"x"}})
		title = v.Field(func(n *bindNote) *string { return &n.Title })
		stars = v.Field(func(n *bindNote) *int { return &n.Meta.Stars })
		return div(Component(show))
	}
	tr := devTree(t, Component(comp), new([]string))
	tr.Frame()
	// Two fields set in one handler: neither loses the other.
	title.Set("b")
	stars.Set(3)
	if title.Get() != "a" {
		t.Error("Set applied before the UI thread took it")
	}
	tr.Frame()
	if got := v.Get(); got.Title != "b" || got.Meta.Stars != 3 || got.Tags[0] != "x" {
		t.Errorf("value %+v", got)
	}
	if parent != 1 || child != 2 {
		t.Errorf("built the parent %d times and the reader %d, want 1 and 2", parent, child)
	}
}

func TestValueFieldOutsideTheStruct(t *testing.T) {
	var v *Value[bindNote]
	comp := func() Node {
		v = UseValue(bindNote{Tags: []string{"x"}, Next: &bindNote{}})
		return div()
	}
	tr := devTree(t, Component(comp), new([]string))
	tr.Frame()
	for name, at := range map[string]func(*bindNote) *string{
		"slice":   func(n *bindNote) *string { return &n.Tags[0] },
		"pointer": func(n *bindNote) *string { return &n.Next.Title },
		"nil":     func(*bindNote) *string { return nil },
	} {
		func() {
			defer func() {
				if s, _ := recover().(string); !strings.Contains(s, "not inside the") {
					t.Errorf("%s: panic %q", name, s)
				}
			}()
			v.Field(at).Get()
			t.Errorf("%s: no panic", name)
		}()
	}
}

// A text field with a Value that no OnChange stores warns at the first
// change, and one whose OnChange is on an ancestor does not.
func TestFrozenFieldWarning(t *testing.T) {
	for _, c := range []struct {
		name string
		root Node
		want int
	}{
		{"alone", div(input(Key("in"), FieldValue("x"))), 1},
		{"form", form(On("change", func(ChangeEvent) {}), input(Key("in"), FieldValue("x"))), 0},
		{"bound", div(input(Key("in"), DefaultValue("x"))), 0},
	} {
		x := newInput(t, c.root, 200, 100)
		var warns []string
		x.tree().warn = func(m string) { warns = append(warns, m) }
		x.w.SetFocused(true)
		x.b.Drain(x.h)
		x.tab()
		x.typeText("ab")
		if len(warns) != c.want || c.want == 1 && !strings.Contains(warns[0], "the Value of <input>, which has no OnChange") {
			t.Errorf("%s: warnings %q, want %d", c.name, warns, c.want)
		}
	}
}
