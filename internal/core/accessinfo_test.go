package core

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
)

// What contract v23 adds to the accessibility tree (ADR-376): relations,
// languages, the geometry and the attributes of texts, the static text
// selection. Core's tests run with TELA_CHECK_SEMANTICS on, so each tree and
// update here is also compared with a full build.

// TestSemanticsRelations: the nodes an element is named and described by.
func TestSemanticsRelations(t *testing.T) {
	title, help, err, self := NewElementRef(), NewElementRef(), NewElementRef(), NewElementRef()
	unmounted := NewElementRef()
	var invalid func(bool)
	tr, _ := snapshotOf(t, div(
		h2(AttachRef(title), Text("Account")),
		div(Role("dialog"), AriaLabelledBy(title)),
		button(AttachRef(self), AriaLabel("Pick"), AriaLabelledBy(title, self, unmounted), Text("x")),
		label(For("email"), Text("Email")),
		Component(func() Node {
			bad, set := UseStateSet(false)
			invalid = set
			return input(ID("email"), AriaDescribedBy(help), AriaErrorMessage(err), AriaInvalid(bad))
		}),
		p(AttachRef(help), Text("We never share it.")),
		p(AttachRef(err), Text("Not an address")),
		label(Text("Name"), input()),
		label(For("zip"), Text("Zip")), input(ID("zip"), AriaLabel("Postal code")),
		button(Text("Plain")),
	))
	id := func(r ElementRef) semantics.NodeID { return semantics.NodeID(r.r.el.semID) }
	check := func(role, name string, labels []semantics.NodeID, desc, msg semantics.NodeID) {
		t.Helper()
		n := mustNode(t, tr, role, name)
		if !slices.Equal(n.LabelledBy, labels) || n.DescribedBy != desc || n.ErrorMessage != msg {
			t.Errorf("%s %q: labelled by %v, described by %d, error %d; want %v, %d, %d", role, name, n.LabelledBy, n.DescribedBy, n.ErrorMessage, labels, desc, msg)
		}
	}
	var labels []semantics.NodeID // of the Label elements, in order
	tr.Semantics().Walk(func(n *semantics.Node) bool {
		if el := tr.liveElement(n.ID); el != nil && el.kind == elemPrimitive && el.box.kind.String() == "label" {
			labels = append(labels, n.ID)
		}
		return true
	})
	if len(labels) != 3 {
		t.Fatalf("%d labels", len(labels))
	}
	check("dialog", "Account", []semantics.NodeID{id(title)}, 0, 0)
	check("button", "Account Pick", []semantics.NodeID{id(title)}, 0, 0) // not itself
	check("textbox", "Email", labels[:1], id(help), 0)
	check("textbox", "Name", labels[1:2], 0, 0)
	check("textbox", "Postal code", nil, 0, 0) // named by its aria-label
	check("button", "Plain", nil, 0, 0)
	invalid(true)
	tr.Frame()
	check("textbox", "Email", labels[:1], id(help), id(err))
	invalid(false)
	tr.Frame()
	check("textbox", "Email", labels[:1], id(help), 0)
}

// TestSemanticsRelationsFollowTheirElements: a label and an error that come
// and go change the relations of the control.
func TestSemanticsRelationsFollowTheirElements(t *testing.T) {
	x := newAccess(t, Component(func() Node {
		on, set := UseState(false)
		msg := UseElementRef()
		return div(button(Text("Toggle"), On("click", func(MouseEvent) { set.Set(!on) })),
			If(on, label(For("email"), Text("Email"))),
			input(ID("email"), AriaInvalid(true), AriaErrorMessage(msg)),
			If(on, p(AttachRef(msg), Text("Required"))))
	}))
	x.on()
	toggle := func() {
		x.act(platform.AccessActionEvent{Node: x.node("button", "Toggle").ID, Action: platform.AccessActionDefault})
	}
	if n := x.node("textbox", ""); n.LabelledBy != nil || n.ErrorMessage != 0 {
		t.Errorf("before: %v, %d", n.LabelledBy, n.ErrorMessage)
	}
	toggle()
	n := x.node("textbox", "Email")
	if len(n.LabelledBy) != 1 || n.ErrorMessage != x.node("paragraph", "").ID {
		t.Fatalf("with a label and an error: %v, %d", n.LabelledBy, n.ErrorMessage)
	}
	if _, ok := x.w.AccessTree().Node(n.LabelledBy[0]); !ok {
		t.Error("the label is not in the tree")
	}
	toggle()
	if n := x.node("textbox", ""); n.LabelledBy != nil || n.ErrorMessage != 0 {
		t.Errorf("after: %v, %d", n.LabelledBy, n.ErrorMessage)
	}
}

// TestSemanticsLanguage: a node has its language where it differs from the
// one around it, the root the app's, and a change of any of them follows.
func TestSemanticsLanguage(t *testing.T) {
	SetDefaultLang("en")
	defer SetDefaultLang("")
	var lang func(string)
	x := newAccess(t, Component(func() Node {
		l, set := UseStateSet("es")
		lang = set
		return div(
			p(Text("Hello")),
			div(Lang(l), h2(Text("Hola")), p(Lang("es"), Text("igual")), div(Class("invisible"), Lang("ja"), button(Class("visible"), Text("Ok")))),
			LangProvider("fr", p(Text("Bonjour"))),
			div(Class("invisible"), Lang("de"), button(Class("visible"), Lang("en"), Text("Fine"))),
		)
	}))
	x.on()
	check := func(what string, want map[string]string) {
		t.Helper()
		tr := x.w.AccessTree()
		got := map[string]string{"root": tr.Language(tr.Root())}
		tr.Walk(func(n *platform.AccessNode, _ int) bool {
			if n.Kind == platform.AccessText {
				got[n.Text] = tr.Language(n.ID)
			}
			if p, ok := tr.Parent(n.ID); ok && n.Language != "" && n.Language == tr.Language(p) {
				t.Errorf("%s: %s %q repeats the language %q of its parent", what, n.Role, n.Name, n.Language)
			}
			return true
		})
		for k, l := range want {
			if got[k] != l {
				t.Errorf("%s: %q in %q, want %q", what, k, got[k], l)
			}
		}
	}
	check("at the start", map[string]string{"root": "en", "Hello": "en", "Hola": "es", "igual": "es", "Ok": "ja", "Bonjour": "fr", "Fine": "en"})
	lang("pt-BR")
	x.w.RequestFrame()
	x.drain()
	check("after Lang changed", map[string]string{"root": "en", "Hello": "en", "Hola": "pt-BR", "igual": "es", "Ok": "ja", "Bonjour": "fr"})
	SetDefaultLang("de")
	x.h.tree.syncLang() // what the posted update does on the UI thread
	x.b.Wake()
	x.drain()
	check("after the default changed", map[string]string{"root": "de", "Hello": "de", "Hola": "pt-BR", "Fine": "en"})
}
