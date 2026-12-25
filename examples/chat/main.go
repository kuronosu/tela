// Command chat is a messaging app screen built on package kit in its default
// style: a sidebar with a search box and the list of conversations, and next
// to it the open conversation with its header, its messages and a composer.
// On a window narrower than 640 px, a phone, the two are two screens: the
// list, then the conversation with a back button. Sending a message shows a
// typing indicator for a moment, then the other side answers.
//
// The whole app is one Store in tela.UseReducer: a draft, a selection and a
// reply are actions on it. The views get comparable pieces of it and a
// function that sends actions, so typing in the composer does not build the
// message list.
//
// Where things are:
//
//   - The model, which knows nothing of the screen: model.go (the Store and
//     its reducer) and data.go (the made-up conversations).
//   - The screen, with the state: chat.go.
//   - Its parts: sidebar.go, header.go, messages.go and composer.go.
//   - Colors: theme.go.
//
// `tela snapshot ./examples/chat` renders it without a window; add --dark
// for the dark theme.
package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

// App is the window; `tela snapshot`, `tela mcp` and the tests read it too.
var App = kit.App(tela.App{
	Title:  "Tela — chat",
	AppID:  "dev.telaui.chat",
	Width:  1100,
	Height: 720,
	Theme:  &theme,
	Root:   Chat{},
})

func main() { tela.Main(App) }
