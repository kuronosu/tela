package lint

// Migrations are the rewrites of the changes that broke the public API,
// newest last (ADR-305). A release that breaks the API adds its entry here
// in the same change, and cites it from the "Breaking" entry of
// CHANGELOG.md as migrate: ID. A break with nothing mechanical to rewrite
// (a changed default, a behavior) says so there instead: migrate: none --
// reason.
//
// Rewrites exist from v0.14.0 on. Breaking changes of earlier releases are
// not here: the project had no outside users yet (ADR-208).
var Migrations = []Migration{
	{
		ID:     "desktop-launch-forwarded",
		Since:  "v0.14.0",
		Note:   "desktop.Launch.Forwarded was removed in v0.14.0: Launch.Source tells a forwarded launch (LaunchForwarded) from the app's own start and from one the OS opened",
		Custom: launchForwarded,
		Example: Example{
			Old: `package example

import "github.com/kuronosu/tela/desktop"

func forwarded(l desktop.Launch) bool { return l.Forwarded }

func fresh(l desktop.Launch) bool { return !l.Forwarded && len(l.Args) > 0 }

func both(a, b desktop.Launch) bool { return a.Forwarded == b.Forwarded }

func build() desktop.Launch { return desktop.Launch{Dir: "/tmp", Forwarded: true} }
`,
			New: `package example

import "github.com/kuronosu/tela/desktop"

func forwarded(l desktop.Launch) bool { return l.Source == desktop.LaunchForwarded }

func fresh(l desktop.Launch) bool { return l.Source != desktop.LaunchForwarded && len(l.Args) > 0 }

func both(a, b desktop.Launch) bool { return (a.Source == desktop.LaunchForwarded) == (b.Source == desktop.LaunchForwarded) }

func build() desktop.Launch { return desktop.Launch{Dir: "/tmp", Source: desktop.LaunchForwarded} }
`,
		},
	},
	{
		ID:     "telatest-app-move",
		Since:  "v0.14.1",
		Note:   "telatest.App.Move was renamed MoveWindow in v0.14.1 (Move moves the window; MouseMove moves the pointer)",
		Member: &MemberRename{Pkg: "telatest", Type: "App", Old: "Move", New: "MoveWindow"},
		Example: Example{
			Old: `package example

import "github.com/kuronosu/tela/telatest"

func move(a *telatest.App) {
	a.Move(10, 20)
	f := a.Move
	f(30, 40)
}
`,
			New: `package example

import "github.com/kuronosu/tela/telatest"

func move(a *telatest.App) {
	a.MoveWindow(10, 20)
	f := a.MoveWindow
	f(30, 40)
}
`,
		},
	},
	{
		ID:     "web-func-call",
		Since:  "v0.14.18",
		Note:   "the functions that web.Query, web.Mutation, web.Stream and web.Socket declare are called themselves since v0.14.18, ListNotes(ctx, req), and have no method Call",
		Custom: webFuncCall,
		Example: Example{
			Old: `package example

import (
	"context"

	"github.com/kuronosu/tela/web"
)

var (
	list  = web.Query[web.None, []string]("example.list")
	add   = web.Mutation[string, web.None]("example.add")
	watch = web.Stream[web.None, string]("example.watch")
	talk  = web.Socket[web.None, int, string]("example.talk")
)

func all(ctx context.Context, q *web.QueryFunc[web.None, []string]) error {
	if _, err := q.Call(ctx, web.None{}); err != nil {
		return err
	}
	if _, err := add.Call(ctx, "milk"); err != nil {
		return err
	}
	for _, err := range watch.Call(ctx, web.None{}, web.Reconnect(nil)) {
		if err != nil {
			return err
		}
	}
	return talk.Call(ctx, web.None{}, func(ctx context.Context, c *web.Conn[int, string]) error {
		return c.Send(1)
	})
}

func both(ctx context.Context) error {
	f := list.Call
	if _, err := f(ctx, web.None{}); err != nil {
		return err
	}
	return all(ctx, list)
}
`,
			New: `package example

import (
	"context"

	"github.com/kuronosu/tela/web"
)

var (
	list  = web.Query[web.None, []string]("example.list")
	add   = web.Mutation[string, web.None]("example.add")
	watch = web.Stream[web.None, string]("example.watch")
	talk  = web.Socket[web.None, int, string]("example.talk")
)

func all(ctx context.Context, q web.QueryFunc[web.None, []string]) error {
	if _, err := q(ctx, web.None{}); err != nil {
		return err
	}
	if _, err := add(ctx, "milk"); err != nil {
		return err
	}
	for _, err := range watch(ctx, web.None{}, web.Reconnect(nil)) {
		if err != nil {
			return err
		}
	}
	return talk(ctx, web.None{}, func(ctx context.Context, c *web.Conn[int, string]) error {
		return c.Send(1)
	})
}

func both(ctx context.Context) error {
	f := list
	if _, err := f(ctx, web.None{}); err != nil {
		return err
	}
	return all(ctx, list)
}
`,
		},
	},
	{
		ID:     "kit-text-fields",
		Since:  "v0.14.18",
		Note:   "the Title and Description of kit's Card, Alert, Dialog and AlertDialog, AlertDialog's Cancel and Action, TitleBar.Title and Separator.Caption are strings since v0.14.18; TitleContent, DescriptionContent... take a component",
		Custom: kitTextField,
		Example: Example{
			Old: `package example

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

func card(name string, n int, note tela.Component) tela.Node {
	var d kit.Dialog
	d.Title, d.Description = Text(name), note
	return Div(
		d,
		kit.Card{Title: Text(name), Description: Textf("%d files", n)},
		kit.Alert{Title: Span(Class("italic"), Text(name)), Description: note},
		kit.Dialog{
			Title:       Text("Delete " + name),
			Description: Text("It is gone at once."),
		},
		kit.AlertDialog{Title: Text("Sure?"), Cancel: Text("No"), Action: Text("Yes")},
		kit.TitleBar{Title: Text(name)},
		kit.Separator{Caption: Text("or")},
	)
}
`,
			New: `package example

import (
	"fmt"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

func card(name string, n int, note tela.Component) tela.Node {
	var d kit.Dialog
	d.Title, d.DescriptionContent = name, note
	return Div(
		d,
		kit.Card{Title: name, Description: fmt.Sprintf("%d files", n)},
		kit.Alert{TitleContent: Span(Class("italic"), Text(name)), DescriptionContent: note},
		kit.Dialog{
			Title:       "Delete " + name,
			Description: "It is gone at once.",
		},
		kit.AlertDialog{Title: "Sure?", Cancel: "No", Action: "Yes"},
		kit.TitleBar{Title: name},
		kit.Separator{Caption: "or"},
	)
}
`,
		},
	},
	{
		ID:     "media-session-player",
		Since:  "v0.14.18",
		Note:   "audio.MediaSession has no Player since v0.14.18: the player is the first argument, audio.UseMediaSession(player, audio.MediaSession{Title: title})",
		Custom: mediaSessionPlayer,
		Example: Example{
			Old: `package example

import "github.com/kuronosu/tela/audio"

type deck struct{ music *audio.Player }

func (d *deck) use(title string, next func()) {
	audio.UseMediaSession(audio.MediaSession{Player: d.music})
	audio.UseMediaSession(audio.MediaSession{Player: d.music, Title: title})
	audio.UseMediaSession(audio.MediaSession{Title: title, Player: d.music})
	audio.UseMediaSession(audio.MediaSession{
		Player: d.music, Title: title,
		OnNext: next,
	})
	audio.UseMediaSession(audio.MediaSession{
		Title:  title,
		Player: d.music, // the one that sounds
	})
}
`,
			New: `package example

import "github.com/kuronosu/tela/audio"

type deck struct{ music *audio.Player }

func (d *deck) use(title string, next func()) {
	audio.UseMediaSession(d.music, audio.MediaSession{})
	audio.UseMediaSession(d.music, audio.MediaSession{Title: title})
	audio.UseMediaSession(d.music, audio.MediaSession{Title: title})
	audio.UseMediaSession(d.music, audio.MediaSession{
		Title:  title,
		OnNext: next,
	})
	audio.UseMediaSession(d.music, audio.MediaSession{
		Title: title,
		// the one that sounds
	})
}
`,
		},
	},
}
