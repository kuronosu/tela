//go:build teladev

package core

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// TestAccessKeys: in a build of tela dev each element has what tells it from
// its siblings, the same in another run of the same code (ADR-387).
func TestAccessKeys(t *testing.T) {
	keys := func(items ...int) map[string]string {
		rows := make([]Child, len(items))
		for i, n := range items {
			rows[i] = WithKey(Component(func() Node { return div(Role("option"), AriaLabel(string(rune('a'+n)))) }), n)
		}
		x := newAccess(t, div(button(Text("Save")), button(Text("Open")), div(Role("listbox"), Fragment(rows...))))
		x.on()
		out := map[string]string{}
		x.w.AccessTree().Walk(func(n *platform.AccessNode, _ int) bool {
			if n.Kind == platform.AccessElement && n.Name != "" {
				if n.Key == "" {
					t.Errorf("%s %q has no key", n.Role, n.Name)
				}
				out[n.Name] = n.Key
			}
			return true
		})
		return out
	}
	a, b := keys(1, 2, 3), keys(3, 2)
	if a["Save"] != b["Save"] || a["Save"] == a["Open"] {
		t.Errorf("Save is %q and %q, Open %q", a["Save"], b["Save"], a["Open"])
	}
	if a["c"] != b["c"] || a["d"] != b["d"] || a["c"] == a["d"] {
		t.Errorf("the rows are %v and %v", a, b)
	}
}
