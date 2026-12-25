package aria

import (
	"reflect"

	"github.com/kuronosu/tela/internal/core"
)

// This file says what a form sends of a checkbox, a radio and a select, when the
// element has an h.Name (core.Choice).

func (o ToggleOptions) choice(toggle func(), st *boolState) *core.Choice {
	c := &core.Choice{
		Kind: core.ChoiceCheckbox, On: st.cur, ReadOnly: o.ReadOnly,
		Followed: o.Selected != nil || o.Indeterminate || o.OnChange != nil || o.OnPress != nil || o.OnPressStart != nil ||
			o.OnPressEnd != nil || o.OnPressChange != nil || o.OnPressUp != nil,
		Set: func(value string) {
			if (value != "") != st.cur {
				toggle()
			}
		},
	}
	if o.Selected == nil {
		c.Reset = func() { st.reset(o.DefaultSelected) }
	}
	return c
}

func (g *radioGroup[K]) choice(k K, checked bool) *core.Choice {
	c := &core.Choice{
		Kind: core.ChoiceRadio, On: checked, ReadOnly: g.cfg.ReadOnly,
		Followed: g.cfg.Value != nil || g.cfg.OnValueChange != nil,
		Set: func(value string) {
			if value != "" {
				g.check(k)
			}
		},
	}
	c.Value, c.NoText = formText(k)
	if g.cfg.Value == nil {
		c.Reset = func() { g.val.reset(g.cfg.DefaultValue) }
	}
	return c
}

func selectChoice[K comparable](o SelectOptions[K], s *collState[K], label func(K) string) *core.Choice {
	c := &core.Choice{
		Kind: core.ChoiceSelect, Placeholder: o.Placeholder,
		Followed: o.Selected.IsSet() || o.OnSelectionChange != nil || o.Open != nil || o.OnOpenChange != nil,
		Options: func() []core.ChoiceOption {
			out := make([]core.ChoiceOption, len(o.Keys))
			for i, k := range o.Keys {
				v, _ := formText(k)
				out[i] = core.ChoiceOption{Value: v, Label: label(k), On: s.sel.Has(k), Disabled: s.isDisabled(k)}
			}
			return out
		},
		Set: func(value string) {
			for _, k := range o.Keys {
				if v, _ := formText(k); v == value {
					s.replaceSelection(k)
					return
				}
			}
		},
	}
	if len(o.Keys) > 0 {
		_, c.NoText = formText(o.Keys[0])
	}
	if !o.Selected.IsSet() {
		c.Reset = func() {
			s.sel = o.DefaultSelected
			if !s.sel.IsSet() {
				s.sel = SelectionOf[K]()
			}
			s.invalidate()
		}
	}
	return c
}

// formText returns what a form sends for a key, or the type of one that it cannot.
func formText[K comparable](k K) (text, noText string) {
	text, ok := core.FormText(k)
	if !ok {
		noText = reflect.TypeFor[K]().String()
	}
	return text, noText
}
