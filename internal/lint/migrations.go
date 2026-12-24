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
}
