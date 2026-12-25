package telatest

import (
	"fmt"
	"testing"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/aria"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/platform"
)

// accessNode returns the node with role and name of the tree that the app's
// window sent.
func (a *App) accessNode(role, name string) *platform.AccessNode {
	a.tb.Helper()
	var found *platform.AccessNode
	a.win.AccessTree().Walk(func(n *platform.AccessNode, _ int) bool {
		if found == nil && n.Role == role && n.Name == name {
			found = n
		}
		return true
	})
	if found == nil {
		a.tb.Fatalf("no %s %q in the bridge's tree:\n%v", role, name, a.win.AccessTree())
	}
	return found
}

// TestAccessListSelection: an assistive technology selects the options of an
// aria.UseListBox without opening them nor moving the focus, as far as its
// selection mode allows; a click opens them.
func TestAccessListSelection(t *testing.T) {
	const (
		sel, add, rem = platform.AccessActionSelect, platform.AccessActionAddToSelection, platform.AccessActionRemoveFromSelection
		all, clr      = platform.AccessActionSelectAll, platform.AccessActionClearSelection
	)
	keys := []string{"a", "b", "c", "d"}
	type step struct {
		key  string // "" for the list
		do   platform.AccessAction
		want string // the selection after it
	}
	for _, c := range []struct {
		name  string
		o     aria.ListBoxOptions[string]
		item  platform.AccessActions
		list  platform.AccessActions
		steps []step
	}{
		{"none", aria.ListBoxOptions[string]{}, 0, 0, nil},
		{"single", aria.ListBoxOptions[string]{SelectionMode: "single"},
			platform.AccessActionsOf(sel, rem), platform.AccessActionsOf(clr),
			[]step{{"b", sel, "[b]"}, {"c", sel, "[c]"}, {"c", sel, "[c]"}, {"b", rem, "[c]"}, {"c", rem, "[]"}, {"a", sel, "[a]"}, {"", clr, "[]"}}},
		{"single required", aria.ListBoxOptions[string]{SelectionMode: "single", DisallowEmptySelection: true},
			platform.AccessActionsOf(sel), 0, []step{{"b", sel, "[b]"}}},
		{"multiple", aria.ListBoxOptions[string]{SelectionMode: "multiple"},
			platform.AccessActionsOf(sel, add, rem), platform.AccessActionsOf(all, clr),
			[]step{{"b", add, "[b]"}, {"c", add, "[b c]"}, {"c", add, "[b c]"}, {"b", rem, "[c]"}, {"a", sel, "[a]"}, {"", all, "[a b c]"}, {"", clr, "[]"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			opened := 0
			o := c.o
			o.Keys, o.DisabledKeys, o.AriaLabel = keys, []string{"d"}, "Files"
			o.OnAction = func(string) { opened++ }
			a := MountFunc(t, func() tela.Node {
				lb := aria.UseListBox(o)
				return h.Div(lb.Props, h.Range(len(keys), func(i int) tela.Node {
					return h.Div(lb.ItemProps(keys[i]), h.Key(keys[i]), h.Text(keys[i]))
				}))
			})
			a.accessOn()
			mask := platform.AccessActionsOf(sel, add, rem, all, clr)
			if got := a.accessNode("option", "a").Actions & mask; got != c.item {
				t.Errorf("an option has %v, want %v", got, c.item)
			}
			if got := a.accessNode("listbox", "Files").Actions & mask; got != c.list {
				t.Errorf("the list has %v, want %v", got, c.list)
			}
			if got := a.accessNode("option", "d").Actions & mask; got != 0 {
				t.Errorf("a disabled option has %v", got)
			}
			focus := a.win.AccessTree().Focus()
			for i, s := range c.steps {
				n := a.accessNode("listbox", "Files")
				if s.key != "" {
					n = a.accessNode("option", s.key)
				}
				a.win.Inject(platform.AccessActionEvent{Node: n.ID, Action: s.do})
				a.settleAfter()
				var got []string
				for _, k := range keys {
					if a.accessNode("option", k).Selected == platform.ToggleTrue {
						got = append(got, k)
					}
				}
				if fmt.Sprint(got) != s.want {
					t.Errorf("step %d (%v %q): selected %v, want %v", i, s.do, s.key, got, s.want)
				}
			}
			if opened != 0 || a.win.AccessTree().Focus() != focus {
				t.Errorf("%d options opened, focus on node %d", opened, a.win.AccessTree().Focus())
			}
			a.win.Inject(platform.AccessActionEvent{Node: a.accessNode("option", "a").ID, Action: platform.AccessActionDefault})
			a.settleAfter()
			// It opens the option when nothing is selected, else it selects.
			if none := c.name != "single required"; none != (opened == 1) {
				t.Errorf("the default action opened %d options", opened)
			}
		})
	}
}
