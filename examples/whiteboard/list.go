package main

import (
	"fmt"
	"strings"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"

	"github.com/kuronosu/tela/examples/whiteboard/icons"
)

// The board in words, for who does not see the drawing or has no pointer.

// itemList is the board as a list. A drawing has no parts that a keyboard or a
// screen reader could reach: here each item is a button that selects it and
// brings it into view, with others to write in it and to delete it.
type itemList struct{ Stage *stage }

func (l itemList) Build() tela.Node {
	if !l.Stage.listing.Get() {
		return nil
	}
	return openList(l)
}

type openList struct{ Stage *stage }

func (l openList) Build() tela.Node {
	s := l.Stage
	items := s.views.Items.Get()
	head := tela.UseElementRef()
	tela.UseMount(func() func() {
		head.Focus()
		return nil
	})
	return Div(Role("region"), AriaLabel("Items"), Class(float, "absolute top-24 bottom-24 left-8 flex w-80 max-w-[calc(100%-3rem)] flex-col"),
		OnKeyDown(func(e tela.KeyboardEvent) {
			if e.Key == tela.KeyEscape {
				e.StopPropagation()
				s.closeList()
			}
		}),
		Div(Class("flex items-center border-b border-foreground/20 ps-4"),
			H2(Ref(head), TabIndex(-1), Class("grow py-3 text-sm font-semibold outline-none"), Text(plural(len(items), "item"))),
			Button(AriaLabel("Close the list"), OnClick(s.closeList), Class("flex size-11 items-center justify-center hover:bg-accent", focus),
				Icon(icons.X, Class("size-4")))),
		If(len(items) == 0, P(Class("p-4 text-sm text-muted-foreground"), Text("Nothing here. Press N, then Enter, for a note."))),
		VirtualList(len(items), nil, func(i int) tela.Node {
			// The one in front first, as they are seen.
			return itemRow{Stage: s, Item: items[len(items)-1-i]}
		}, Class("min-h-0 flex-1"), AriaLabel("Items, the front one first"), ItemHeight(44),
			ItemKey(func(i int) string { return items[len(items)-1-i].ID })),
	)
}

type itemRow struct {
	Stage *stage
	Item  *Item
}

func (r itemRow) Build() tela.Node {
	s, it := r.Stage, r.Item
	on := s.picked.Get()[it.ID]
	name := it.describe()
	button := func(label string, icon tela.Icon, f func()) tela.Node {
		return Button(AriaLabel(label), OnClick(f), Class("flex size-11 shrink-0 items-center justify-center hover:bg-accent", focus),
			Icon(icon, Class("size-4")))
	}
	return Div(Class("flex h-11 items-center", map[bool]string{true: "bg-accent"}[on]),
		Button(AriaPressed(on), AriaLabel(name+", by "+it.By), Class("h-full min-w-0 grow truncate ps-4 pe-2 text-start text-xs", focus), Text(name),
			OnClick(func() {
				s.use(Select)
				s.pick(it.ID)
				s.show(it.Box())
			})),
		If(it.hasText(), button("Write in "+name, icons.Pencil, func() {
			s.use(Select)
			s.edit(it.ID)
		})),
		button("Delete "+name, icons.Trash2, func() {
			s.pick(it.ID)
			s.remove()
		}),
	)
}

// ---- What an item is called, and what is selected.

func kindName(k Kind) string {
	switch k {
	case KindPen:
		return "stroke"
	case KindRect:
		return "rectangle"
	}
	return string(k)
}

// describe says what an item is, in a few words.
func (it *Item) describe() string {
	name := kindName(it.Kind)
	name = strings.ToUpper(name[:1]) + name[1:]
	if it.Tone != Plain {
		name += ", " + toneNames[it.Tone]
	}
	if text := strings.Join(strings.Fields(it.Text), " "); text != "" {
		return name + ": " + text
	}
	return name
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// selectedText says what is selected, "" for nothing.
func (s *stage) selectedText() string {
	picked := s.picked.Get()
	for id := range picked {
		if it := s.c.Item(id); it != nil && len(picked) == 1 {
			return "Selected: " + it.describe()
		}
	}
	if len(picked) == 0 {
		return ""
	}
	return fmt.Sprintf("%d items selected", len(picked))
}
