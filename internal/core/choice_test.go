package core

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// made is a checkbox, or a radio that sends value, as a hook of package aria
// makes it.
func made(key string, kind ChoiceKind, value string, on bool, props ...Child) Node {
	return Component(func() Node {
		is, set := UseState(on)
		flip := func(MouseEvent) { set.Set(!is) }
		c := &Choice{Kind: kind, On: is, Value: value, Set: func(v string) { set.Set(v != "") }, Reset: func() { set.Set(on) }}
		return button(append([]Child{ChoiceProps(c, On("click", flip), AriaChecked(is)), Key(key), Class("size-4"), Text("made")}, props...)...)
	})
}

func madeSelect(name string, off bool) Node {
	return Component(func() Node {
		v, set := UseState("a")
		c := &Choice{Kind: ChoiceSelect, Set: func(to string) { set.Set(to) }, Options: func() (all []ChoiceOption) {
			for _, o := range []string{"a", "b"} {
				all = append(all, ChoiceOption{Value: o, On: o == v, Disabled: off && o == "b"})
			}
			return all
		}}
		return button(ChoiceProps(c), Name(name), Key(name), Text(v))
	})
}

func TestChoicesInAForm(t *testing.T) {
	var got []FormField
	var reset func()
	x := newInput(t, form(SubmitTo(&FormAction{Submit: func(f []FormField, r func()) { got, reset = f, r }}),
		made("terms", ChoiceCheckbox, "", false, Name("terms")), made("news", ChoiceCheckbox, "", true, Name("news")),
		made("none", ChoiceCheckbox, "", true), made("off", ChoiceCheckbox, "", true, Name("off"), Disabled(true)),
		made("free", ChoiceRadio, "free", false, Name("plan")), made("pro", ChoiceRadio, "pro", true, Name("plan")),
		madeSelect("fruit", false), button(Key("send"), Class("size-4"), Text("Send"))), 300, 300)
	send := func(want string) {
		t.Helper()
		got = nil
		x.click(x.center("send"))
		var all []string
		for _, f := range got {
			all = append(all, f.Name+" "+f.Value)
		}
		if s := strings.Join(all, ", "); s != want {
			t.Errorf("sent %s, want %s", s, want)
		}
	}
	const first = "news on, plan pro, fruit a"
	send(first)
	x.click(x.center("terms"))
	x.click(x.center("news"))
	send("terms on, plan pro, fruit a")
	reset()
	x.settle()
	send(first)
}

func TestFormText(t *testing.T) {
	type size int
	type name string
	for _, c := range []struct {
		key  any
		want string
		ok   bool
	}{
		{name("a b"), "a b", true}, {size(-3), "-3", true}, {uint8(7), "7", true}, {true, "true", true},
		{float32(0.1), "0.1", true}, {1e21, "1e+21", true}, {struct{ A int }{1}, "", false}, {new(int), "", false}, {nil, "", false},
	} {
		if got, ok := FormText(c.key); got != c.want || ok != c.ok {
			t.Errorf("FormText(%v) = %q, %v", c.key, got, ok)
		}
	}
	defer func() {
		if v := fmt.Sprint(recover()); !strings.Contains(v, `Name("at") on a radio whose keys are of type image.Point`) {
			t.Errorf("a key that is no text: %s", v)
		}
	}()
	newInput(t, button(ChoiceProps(&Choice{Kind: ChoiceRadio, NoText: "image.Point"}), Name("at")), 300, 300)
}

// What was checked and chosen in a page is so in the program that comes after.
func TestAheadChoices(t *testing.T) {
	var got []FormField
	app := func() Node {
		return form(SubmitTo(&FormAction{Submit: func(f []FormField, _ func()) { got = f }}),
			input(Key("text"), Name("text")), made("terms", ChoiceCheckbox, "", false, Name("terms")), made("news", ChoiceCheckbox, "", true, Name("news")),
			made("off", ChoiceCheckbox, "", false, Name("off"), Disabled(true)),
			made("free", ChoiceRadio, "1", false, Name("plan")), made("pro", ChoiceRadio, "2", false, Name("plan")),
			madeSelect("fruit", false), button(Key("send"), Class("size-4"), Text("Send")))
	}
	ref := func(at, of int, name, value string, checked bool) aheadRef {
		return aheadRef{at: at, of: of, name: name, value: value, checked: checked, start: -1, end: -1}
	}
	for name, of := range map[string]int{"in their places": 7, "by their names": 9} {
		terms := ref(1, of, "terms", "on", true)
		x := openAhead(t, app(), aheadState{focus: &terms, click: &aheadRef{button: true, at: 0, of: 1, words: "Send"}, fields: []aheadRef{
			terms, ref(2, of, "news", "on", false), ref(3, of, "off", "on", true),
			ref(4, of, "plan", "1", false), ref(5, of, "plan", "2", true), ref(6, of, "fruit", "b", false), ref(8, of, "gone", "on", true)}})
		if want := []FormField{{Name: "text"}, {Name: "terms", Value: "on"}, {Name: "plan", Value: "2"}, {Name: "fruit", Value: "b"}}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: sent %v, want %v", name, got, want)
		}
		if f := focusedName(x.tree()); f != "terms" {
			t.Errorf("%s: the focus is on %s", name, f)
		}
	}
	// Not where no page has them as fields: a form without an action.
	x := openAhead(t, form(made("terms", ChoiceCheckbox, "", false, Name("terms"))), aheadState{fields: []aheadRef{ref(0, 1, "terms", "on", true)}})
	if keyed(x.tree(), "terms").node.d.choice.On {
		t.Error("a checkbox that is a button in the page was checked")
	}
}
