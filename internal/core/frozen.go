package core

import (
	"fmt"
	"strings"
)

// A controlled value with no handler for its change is the mistake that says
// nothing: the control shows the same value whatever the user does. React
// warns when it renders one; here the warning waits for the user (or a test)
// to try, so that a value that is only shown warns of nothing.

// FrozenValue returns what a control calls when the user changed a value
// that the app gives with no handler for the change: a dev warning, once per
// place. control is its name ("kit.Switch"), value and handler are the names
// of its two fields ("Checked", "OnCheckedChange") and bind that of the
// field that is both ("Bind", "BindOpen"). It is for package kit, in the
// build of the control; the func is for the UI thread.
func FrozenValue(control, value, handler, bind string) func() {
	el := currentElement("FrozenValue")
	return func() { el.tree.warnFrozen(el.parent, control, value, handler, bind) }
}

// warnFrozenField is the warning of a text field with a Value whose OnChange
// nothing heard; it names the control of package kit that the field is in.
func (t *Tree) warnFrozenField(f *field) {
	for el := f.el.parent; el != nil; el = el.parent {
		if el.kind == elemComponent {
			if pkg, name := componentName(el); pkg == "kit" {
				t.warnFrozen(el.parent, name, "Value", "OnValueChange", "Bind")
				return
			}
			break
		}
	}
	t.warnFrozen(f.el.parent, "<"+f.el.node.d.elem.String()+">", "Value", "OnChange", "Bind")
}

func (t *Tree) warnFrozen(at *Element, control, value, handler, bind string) {
	in := ""
	for el := at; el != nil && in == ""; el = el.parent {
		if el.kind == elemComponent && el.comp.ctx == nil && !el.comp.presence {
			if pkg, name := componentName(el); pkg == "" {
				in = " in " + name
			}
		}
	}
	// What only shows a value is disabled; an overlay shown open for that
	// has its DefaultOpen.
	show := ". One that is only for show takes Disabled (a text field, ReadOnly)"
	if bind == "BindOpen" {
		show = ""
	}
	t.warnOnce("frozen:"+control+in, func() string {
		return fmt.Sprintf("tela: the user changed the %s of %s%s, which has no %s, so it went back to the value it had. Store the change with %s, or use %s; without %s the control keeps its own state%s",
			value, control, in, handler, handler, bind, value, show)
	})
}

// componentName returns the name of component el without the path of its
// package ("main.Settings"), and the package when it is one of Tela's own
// that an app builds with, else "".
func componentName(el *Element) (pkg, name string) {
	name = el.comp.name()
	if p, ok := strings.CutPrefix(name, "github.com/kuronosu/tela/"); ok {
		switch p, _, _ = strings.Cut(p, "."); p {
		case "kit", "aria", "h", "router":
			pkg = p
		}
	}
	return pkg, name[strings.LastIndexByte(name, '/')+1:]
}
