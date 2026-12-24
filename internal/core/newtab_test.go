package core

import (
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/style"
)

func TestLinksInNewTabs(t *testing.T) {
	var r recorder
	prevent := ""
	root := div(Class("p-10"),
		On("click", func(MouseEvent) { r.add("around") }),
		Primitive(style.KindA, Key("link"), Class("block size-20"), Href("/there"), Text("x"),
			On("mouseup", func(e MouseEvent) {
				if prevent == "mouseup" {
					e.PreventDefault()
				}
			}),
			On("click", func(e MouseEvent) {
				if OpensTab(e) {
					r.add("tab")
				} else {
					r.add("here")
				}
				if prevent == "click" {
					e.PreventDefault()
				}
			})),
		button(Key("button"), Class("block size-20"), Text("y")))
	middle := func(e platform.PointerEvent) platform.PointerEvent {
		e.Button = platform.ButtonMiddle
		if e.Buttons != 0 {
			e.Buttons = platform.ButtonMiddle.Mask()
		}
		return e
	}
	primary := func(y float32, m platform.Modifiers) []platform.PointerEvent {
		return []platform.PointerEvent{withMods(down(50, y), m), withMods(up(50, y), m)}
	}
	wheel := []platform.PointerEvent{middle(down(50, 50)), middle(up(50, 50))}
	for _, c := range []struct {
		name    string
		fl      platform.Flavor
		desktop bool
		prevent string
		events  []platform.PointerEvent
		log     string
		opens   bool
	}{
		{name: "plain", events: primary(50, 0), log: "here around"},
		{name: "ctrl", events: primary(50, platform.ModCtrl), log: "tab around", opens: true},
		{name: "shift", events: primary(50, platform.ModShift), log: "tab around", opens: true},
		{name: "alt", events: primary(50, platform.ModAlt|platform.ModCtrl), log: "here around"},
		{name: "meta", events: primary(50, platform.ModSuper), log: "here around"},
		{name: "command", fl: platform.FlavorMac, events: primary(50, platform.ModSuper), log: "tab around", opens: true},
		{name: "prevented", prevent: "click", events: primary(50, platform.ModCtrl), log: "tab around"},
		{name: "a button", events: primary(130, platform.ModCtrl), log: "around"},
		{name: "middle", events: wheel, opens: true},
		{name: "middle prevented", prevent: "mouseup", events: wheel},
		{name: "middle released elsewhere", events: []platform.PointerEvent{middle(down(50, 50)), middle(up(50, 130))}},
		{name: "desktop", desktop: true, events: primary(50, platform.ModCtrl), log: "here around"},
		{name: "desktop, middle", desktop: true, events: wheel},
	} {
		t.Run(c.name, func(t *testing.T) {
			fl := c.fl
			if fl == platform.FlavorHost {
				fl = platform.FlavorLinux
			}
			o := headless.Options{Size: platform.Size{W: 400, H: 300}, History: "/"}
			if c.desktop {
				o.History = ""
			}
			b := headless.New(o)
			h, err := NewHost(b, Options{Config: Config{Fonts: testFonts, Flavor: fl}, Root: root})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(h.stopTimer)
			b.Drain(h)
			r.reset()
			prevent = c.prevent
			w := h.Window().(*headless.Window)
			for _, e := range append([]platform.PointerEvent{move(50, 50)}, c.events...) {
				w.Inject(e)
			}
			b.Drain(h)
			if got := r.String(); got != c.log {
				t.Errorf("handlers: %q, want %q", got, c.log)
			}
			var opened, want []string
			for _, o := range b.Opened() {
				opened = append(opened, o.Target)
			}
			if c.opens {
				want = []string{"/there"}
			}
			if !slices.Equal(opened, want) {
				t.Errorf("opened %q, want %q", opened, want)
			}
		})
	}
}
