package main

import (
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/router"

	"github.com/kuronosu/tela/examples/whiteboard/icons"
)

// notice is what there is to tell the person, which goes after a while.
type notice struct{ text *tela.Value[string] }

func useNotice() notice { return notice{tela.UseValue("")} }

func (n notice) say(text string) { n.text.Set(text) }

func (n notice) close() { n.text.Set("") }

// share copies the link of the board, and says how that went.
func (n notice) share(link string) {
	if err := desktop.WriteClipboardText(link); err != nil {
		n.say("The link could not be copied: " + link)
		return
	}
	n.say("Link copied. Whoever has it can draw here.")
}

// use returns what there is to say, "" for nothing, and takes it away after a
// while. It is a hook, for the component that shows it.
func (n notice) use() string {
	text := n.text.Get()
	var hide time.Duration
	if text != "" {
		hide = 5 * time.Second
	}
	tela.UseTimeout(hide, n.close, text)
	return text
}

// notices is a small card with how things are when they are not as usual, and
// with what was not done.
type notices struct {
	State *tela.Value[State]
	Note  notice
}

func (n notices) Build() tela.Node {
	state := n.State.Get()
	slow, setSlow := tela.UseState(false) // a board that opens at once says nothing
	var wait time.Duration
	if state.Phase == Connecting {
		wait = 600 * time.Millisecond
	}
	tela.UseTimeout(wait, func() { setSlow.Set(true) })
	// For who closes the tab; the text is for who goes to another page of the app.
	tela.UseUnsavedChanges(state.Phase == Offline && state.Saving)
	tela.UseEffectDo(func() {
		if state.Refusals > 0 {
			n.Note.say("A change could not be saved. " + state.Refused)
		}
	}, state.Refusals)
	note := n.Note.use()

	text := note
	switch {
	case state.Phase == Failed:
		return Div(Role("alert"), Class("absolute inset-0 flex items-center justify-center p-6"),
			Div(Class(float, "flex max-w-sm flex-col items-start gap-3 p-5"),
				P(Class("text-sm font-semibold"), Text("The board did not open")),
				P(Class("text-sm"), Text(state.Err)),
				router.Link{To: "/", Class: linkClass, Text: "Go to the start"}))
	case note != "":
	case state.Phase == Offline:
		text = "No connection. Stay on this board: what you do is sent when it is back."
	case state.Phase == Connecting && slow:
		text = "Opening the board…"
	}
	return Div(Role("status"), Class("pointer-events-none absolute inset-x-0 top-24 flex justify-center px-8"),
		If(text != "", Div(Class(float, "pointer-events-auto flex max-w-md items-center gap-3 py-2 ps-4 pe-2 text-sm"),
			Span(Class("py-1 pe-2"), Text(text)),
			If(note != "", Button(AriaLabel("Close"), keepFocus(), OnClick(n.Note.close),
				Class("flex size-7 shrink-0 items-center justify-center hover:bg-accent", focus), Icon(icons.X, Class("size-4")))))),
	)
}
