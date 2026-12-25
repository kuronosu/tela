package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/examples/notes/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/oauth"
)

// The account and the sync of the rail. accountPanel is a component of its
// own, so that everything about the sign-in (oauth.UseSession) and the sync
// (tela.UseAsync) lives in one place.

// keyAccountName is the setting that remembers whose notes are synced
// (shown before the first sync of a session answers).
const keyAccountName = "accountName"

// keySignedIn is the setting that remembers that an account is there. Only
// then are its tokens read at the start: reading the keyring may ask the user
// to unlock it, which a user who never signed in has no reason to.
const keySignedIn = "signedIn"

// syncDelay is how long after the last edit the changes are pushed.
const syncDelay = 2 * time.Second

// oauthConfig is the OAuth client of a server: the endpoints are at the
// paths a server of Notes serves (demo.go).
func oauthConfig(s serverInfo) oauth.Config {
	return oauth.Config{
		ClientID:   s.ClientID,
		AuthURL:    s.URL + "/authorize",
		TokenURL:   s.URL + "/token",
		RevokeURL:  s.URL + "/revoke",
		Scopes:     []string{"notes"},
		SecretName: "notes-account",
	}
}

// accountPanel is the sign-in and the sync status at the foot of the rail.
type accountPanel struct {
	// Server is the server of the account; the zero value runs the demo
	// server while the panel is mounted.
	Server serverInfo
	// Edits counts the edits that wait for the server (libState.Edits);
	// Pending is how many notes and deletions it does not have yet.
	Edits, Pending int
	// Snapshot returns the library as it is now, for a sync to read; Apply
	// puts the outcome of a sync in it.
	Snapshot func() snapshot
	Apply    func(syncResult)
	// Preview draws the signed-out card and nothing else.
	Preview bool
}

func (p accountPanel) Build() tela.Node {
	if p.Preview {
		// A snapshot has no running app, which the keyring and the sign-in
		// need: it draws the signed-out card.
		return accountCard(Span(Class(accountText), Text("Sign in to keep your notes on every device.")),
			kit.Button{Variant: kit.Outline, Size: kit.Sm, Icon: icons.LogIn, Text: "Sign in"})
	}
	return liveAccount(p)
}

// accountText is the small muted text of the account card.
const accountText = "text-[0.75rem] leading-4 text-muted-foreground"

// accountCard is the card of the account at the foot of the rail.
func accountCard(children ...tela.Child) tela.Node {
	return Div(Class("flex flex-col gap-2 rounded-lg border border-border bg-background/60 p-2.5"), Role("group"), AriaLabel("Account"),
		Fragment(children...))
}

// liveAccount is accountPanel in a running app: the card that offers to sign
// in until there is an account, or one is asked for, and the account then.
type liveAccount accountPanel

func (p liveAccount) Build() tela.Node {
	before, _ := desktop.UseSetting(keySignedIn, false)
	name, _ := desktop.UseSetting(keyAccountName, "") // what older versions stored
	// Decided at the start: signing out keeps the session, which has still to
	// revoke the tokens.
	open, setOpen := tela.UseState(before || name != "")
	ask, setAsk := tela.UseState(false)
	if !open {
		return signedOutCard(func() { setAsk.Set(true); setOpen.Set(true) })
	}
	return sessionAccount{Panel: accountPanel(p), SignIn: ask}
}

// signedOutCard is the card of the account when there is none.
func signedOutCard(signIn func()) tela.Node {
	return accountCard(
		P(Class(accountText), Text("Sign in to keep your notes on every device.")),
		kit.Button{Variant: kit.Outline, Size: kit.Sm, Icon: icons.LogIn, OnClick: signIn, Text: "Sign in"},
	)
}

// sessionAccount is accountPanel with the sign-in and the sync running.
type sessionAccount struct {
	Panel accountPanel
	// SignIn starts signing in when the component mounts.
	SignIn bool
}

func (p sessionAccount) Build() tela.Node {
	a := useAccount(p.Panel)
	tela.UseMount(func() func() {
		if p.SignIn {
			a.session.SignIn()
		}
		return nil
	})
	switch a.session.Status {
	case oauth.SigningIn:
		return accountCard(
			P(Class(accountText), Text("Finish signing in in your browser…")),
			kit.Button{Variant: kit.Outline, Size: kit.Sm, OnClick: a.session.Cancel, Text: "Cancel"},
		)
	case oauth.Failed:
		return accountCard(
			P(Class("text-[0.75rem] leading-4 text-gold"), Text(signInProblem(a.session.Err))),
			kit.Button{Variant: kit.Outline, Size: kit.Sm, Icon: icons.LogIn, OnClick: a.session.SignIn, Text: "Try again"},
		)
	case oauth.SignedIn:
		return accountCard(
			accountStatus(a, p.Panel.Pending),
			Div(Class("flex gap-1"),
				kit.Button{Variant: kit.Outline, Size: kit.Sm, Class: "min-w-0 flex-1 px-2 text-[0.75rem]", Disabled: a.sync.Loading,
					OnClick: a.syncNow, Text: "Sync now"},
				kit.Button{Variant: kit.Ghost, Size: kit.Sm, Class: "min-w-0 flex-1 px-2 text-[0.75rem]", OnClick: a.session.SignOut, Text: "Sign out"},
			),
		)
	case oauth.SignedOut:
		return signedOutCard(a.session.SignIn)
	}
	return nil // the stored tokens are being read
}

// accountStatus is who signed in, how the sync is, and what waits for it.
func accountStatus(a accountState, pending int) tela.Node {
	who := a.name
	if who == "" {
		who = "Signed in"
	}
	icon, line := icons.CloudCheck, "Signed in"
	switch {
	case a.sync.Loading:
		icon, line = icons.RefreshCw, "Syncing…"
	case a.sync.Err != nil && !a.refused():
		icon, line = icons.CloudOff, "Offline"
	case !a.sync.Data.At.IsZero():
		line = "Synced " + a.sync.Data.At.Format("15:04")
	}
	waiting := ""
	if pending > 0 && !a.sync.Loading {
		waiting = plural(pending, "change") + " waiting"
		if icon == icons.CloudCheck {
			icon = icons.Cloud
		}
	}
	iconClass := "size-3 shrink-0"
	if a.sync.Loading {
		iconClass += " animate-spin"
	}
	return Div(Class("flex items-center gap-2"),
		Span(Class("flex size-7 shrink-0 items-center justify-center rounded-full bg-gold/10 text-[0.75rem] font-semibold text-gold dark:bg-gold/15"),
			AriaHidden(true), Text(initial(who))),
		Div(Class("flex min-w-0 flex-1 flex-col"),
			Span(Class("truncate text-[0.8125rem] leading-4 font-medium"), Text(who)),
			Span(Class("flex items-center gap-1 truncate", accountText), Icon(icon, Class(iconClass)), Span(Class("truncate"), Text(line))),
			If(waiting != "", Span(Class("truncate text-[0.6875rem] leading-4 text-gold"), Text(waiting))),
		),
	)
}

// accountState is the sign-in and the sync that goes with it.
type accountState struct {
	session oauth.State
	name    string // of who signed in; "" until a sync brings it
	sync    tela.Async[syncResult]
	kick    tela.Setter[int]
}

// syncNow syncs without waiting for an edit.
func (a accountState) syncNow() { a.kick.Update(func(n int) int { return n + 1 }) }

// refused is whether the server no longer accepts the sign-in.
func (a accountState) refused() bool { return errors.Is(a.sync.Err, errUnauthorized) }

// useAccount signs in to the server of p and syncs the library with it: when the
// sign-in is done, when the user asks, and syncDelay after the edits stop.
func useAccount(p accountPanel) accountState {
	server := useServer(p.Server)
	session := oauth.UseSession(oauthConfig(server))
	signedIn := session.Status == oauth.SignedIn
	name, setName := desktop.UseSetting(keyAccountName, "")
	_, setSignedIn := desktop.UseSetting(keySignedIn, false)
	kicked, kick := tela.UseState(0)
	settled := tela.UseDebounced(p.Edits, syncDelay)

	// A change of any of these cancels the sync in flight and starts again; the
	// result of a canceled one is dropped.
	run := tela.UseAsync(func(ctx context.Context) (syncResult, error) {
		if !signedIn {
			return syncResult{}, nil
		}
		return runSync(ctx, syncer{base: server.URL, hc: session.Session().Client(ctx)}, p.Snapshot())
	}, signedIn, kicked, settled)
	a := accountState{session: session, name: name, sync: run, kick: kick}

	// A result is applied once, on the UI thread.
	tela.UseEffectDo(func() {
		if run.Data.Run != 0 {
			p.Apply(run.Data)
			setName.Set(run.Data.Name)
		}
	}, run.Data.Run)
	// A server that no longer knows the token ends the session.
	toast, refused := kit.UseToast(), a.refused()
	tela.UseEffectDo(func() {
		if refused {
			toast.Error("You were signed out", kit.ToastDescription("The server did not accept the sign-in any more."))
			session.SignOut()
		}
	}, refused)
	tela.UseEffectDo(func() {
		switch session.Status {
		case oauth.SignedIn:
			setSignedIn.Set(true)
		case oauth.SignedOut:
			setSignedIn.Set(false)
			setName.Set("")
		}
	}, session.Status)
	return a
}

// useServer is the server of the account. Without one it runs the demo (demo.go)
// for as long as the component is mounted, so that sign-in and sync work on one
// machine, offline.
func useServer(s serverInfo) serverInfo {
	demo := tela.UseOnce(func() *demoServer {
		if s.URL != "" {
			return nil
		}
		d, err := startDemo()
		if err != nil {
			return nil // the sign-in will say that it cannot reach the server
		}
		return d
	})
	tela.UseMount(func() func() {
		return func() {
			if demo != nil {
				demo.Close()
			}
		}
	})
	if demo != nil {
		return demo.Info
	}
	return s
}

// signInProblem says why a sign-in failed, in a few words.
func signInProblem(err error) string {
	switch {
	case errors.Is(err, oauth.ErrAccessDenied):
		return "The sign-in was declined."
	case errors.Is(err, oauth.ErrExpired):
		return "The sign-in expired."
	case err == nil:
		return "The sign-in did not finish."
	}
	msg := err.Error()
	if len(msg) > 120 {
		msg = msg[:120] + "…"
	}
	return fmt.Sprintf("The sign-in failed: %s", msg)
}

// initial is the first letter of a name, upper case.
func initial(name string) string {
	r, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
	return strings.ToUpper(string(r))
}
