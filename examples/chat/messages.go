package main

import (
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/chat/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// Messages is the scrolling list of a conversation: its rows, and the
// typing indicator while a reply is coming. It is a VirtualList, as a chat
// history should be (a long one builds only the rows in view), and it scrolls
// to its last row when it opens and whenever a row is added.
type Messages struct {
	Person Person
	Thread *Thread
	Typing bool
	Today  time.Time
}

func (m Messages) Build() tela.Node {
	list := tela.UseElementRef()
	rows := m.Thread.Items(m.Person.Name, m.Today)
	count := len(rows)
	if m.Typing {
		count++ // the indicator is a row at the end
	}

	// Whether the list is on screen: in a narrow window it is not displayed
	// until its conversation is opened, and a list with no size cannot scroll.
	size := tela.UseSize(list).Get()
	shown := size.Width > 0

	// A layout effect runs after layout and before paint, so the first frame
	// of a message is already scrolled to it: no flash at the top. It runs
	// again when the list shows, a row comes or the indicator toggles (the
	// count alone would miss the indicator turning into the reply). ScrollToIndex keeps the row
	// aligned while the rows around it are measured, which a list that has
	// not measured them yet needs.
	tela.UseLayoutEffect(func() func() {
		list.ScrollToIndex(count-1, tela.AlignEnd)
		return nil
	}, len(rows), m.Typing, shown)

	// A list that gets lower, as when a phone's keyboard opens, keeps its last
	// message in view, unless the user has scrolled up to read.
	reading := tela.UseRef(false)
	tela.UseLayoutEffect(func() func() {
		if !reading.Current {
			list.ScrollToIndex(count-1, tela.AlignEnd)
		}
		return nil
	}, size.Height)

	if count == 0 {
		return Empty{Name: m.Person.Name}
	}
	return VirtualList(count, func(int) float32 { return 56 },
		func(i int) tela.Component {
			switch {
			case i < len(rows) && rows[i].Day != "":
				return DaySeparator{Day: rows[i].Day}
			case i < len(rows):
				return Bubble{rows[i]}
			}
			return Typing{Name: m.Person.Name}
		},
		ItemKey(func(i int) string {
			if i < len(rows) {
				return rows[i].Key
			}
			return "typing"
		}),
		Ref(list), OnScroll(func(e tela.ScrollEvent) {
			reading.Current = e.ScrollTop+e.ClientHeight < e.ScrollHeight-8
		}),
		Class("flex-1 py-5"), Role("log"), AriaLabel("Conversation with "+m.Person.Name),
	)
}

// column is the classes of a row of the list: the messages sit in a column of
// at most 768 px, centered in a wider window.
const column = "mx-auto w-full max-w-3xl px-6 max-[640px]:px-4"

// Empty is what a conversation without messages says.
type Empty struct{ Name string }

func (e Empty) Build() tela.Node {
	return Div(Class("flex flex-col items-center gap-2 py-24 text-center"),
		Div(Class("flex size-12 items-center justify-center rounded-full bg-muted text-muted-foreground"),
			Icon(icons.MessageSquare, Class("size-5"))),
		P(Class("text-sm font-medium"), Text("No messages yet")),
		P(Class("text-sm text-muted-foreground"), Textf("Say hello to %s.", e.Name)),
	)
}

// DaySeparator names the day of the messages under it.
type DaySeparator struct{ Day string }

func (d DaySeparator) Build() tela.Node {
	return Div(Class(column, "flex items-center gap-3 py-4 text-xs font-medium text-muted-foreground"),
		kit.Separator{Class: "flex-1"}, Text(d.Day), kit.Separator{Class: "flex-1"})
}

// Bubble is a message. The bubbles of one side that follow each other are a
// group: tight spacing, the corners that touch squared off, and the time and
// read state only under the last.
type Bubble struct{ Item Item }

func (b Bubble) Build() tela.Node {
	i, m := b.Item, b.Item.Msg
	// Your bubbles are on the right in the primary color and theirs on the
	// left in a muted one; the corner on the sender's side is squared where
	// the bubble touches the next or the previous one, and has a small tail
	// on the last.
	side, bubble := "items-start", "rounded-2xl bg-muted text-foreground"
	top, bottom, tail := "rounded-tl-md", "rounded-bl-md", "rounded-bl-sm"
	if m.Mine {
		side, bubble = "items-end", "rounded-2xl bg-primary text-primary-foreground"
		top, bottom, tail = "rounded-tr-md", "rounded-br-md", "rounded-br-sm"
	}
	return Div(Class(column, "flex flex-col", side), IfElse(i.First, Class("pt-3"), Class("pt-0.5")),
		Role("article"), AriaLabel(i.From+", "+m.At.Format("3:04 PM")),
		Div(Class("max-w-[75%] px-3.5 py-2 text-sm leading-relaxed whitespace-pre-wrap max-[640px]:max-w-[85%]", bubble),
			If(!i.First, Class(top)), IfElse(i.Last, Class(tail), Class(bottom)),
			Text(m.Text)),
		If(i.Last, Div(Class("mt-1 flex items-center gap-1 px-1 text-[0.6875rem] text-muted-foreground max-[640px]:text-xs"),
			Text(m.At.Format("3:04 PM")),
			If(m.Mine, Receipt{Read: m.Read}))),
	)
}

// Receipt is the tick after the time of a message of yours: one when it
// was sent, two in the primary color when they have read it.
type Receipt struct{ Read bool }

func (r Receipt) Build() tela.Node {
	if r.Read {
		return Icon(icons.CheckCheck, Class("size-3.5", accent), AriaLabel("Read"), Role("img"))
	}
	return Icon(icons.Check, Class("size-3.5"), AriaLabel("Sent"), Role("img"))
}

// Typing is the bubble of three bouncing dots that stands for the reply.
// The dots are the same animate-bounce keyframes, started a fraction of a
// second apart by the delay in the animation shorthand.
type Typing struct{ Name string }

func (t Typing) Build() tela.Node {
	dot := func(animation string) tela.Node {
		return Span(Class("size-1.5 rounded-full bg-muted-foreground/70", animation))
	}
	return Div(Class(column, "pt-3"),
		Div(Class("flex w-fit items-center gap-1 rounded-2xl rounded-bl-md bg-muted px-4 py-3.5"),
			Role("status"), AriaLabel(t.Name+" is typing"),
			dot("animate-[bounce_1s_0ms_infinite]"), dot("animate-[bounce_1s_150ms_infinite]"), dot("animate-[bounce_1s_300ms_infinite]")))
}
