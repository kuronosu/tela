# Recipe: app

Questions: several screens, back and forward, deep links; signing in with OAuth; updating the app; searching as the user types; asking before the window closes.

## Screens (`tela/router`)

React Router's names over a memory history of 50 entries (in a browser, the page's address):

```go
package shell

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/router"
)

func Screens() tela.Node {
	return router.Router{Scheme: "notes", Children: Div(Class("flex h-full flex-col"), // notes://notes/3 opens /notes/3
		Div(Class("flex gap-4 p-3"),
			router.Link{To: "/", Text: "Home"},
			router.Link{To: "/notes", Text: "Notes"}),
		router.Routes(
			router.Route{Path: "/", Element: tela.C(Home)},
			router.Route{Path: "/notes", Element: tela.C(Notes), Children: []router.Route{
				{Index: true, Element: tela.C(PickNote)},
				{Path: ":id", Element: tela.C(Note)},
			}},
			router.Route{Path: "*", Element: router.Navigate{To: "/"}},
		))}
}

func Home() tela.Node     { return Text("Home") }
func Notes() tela.Node    { return Div(H2(Text("Notes")), router.Outlet()) }
func PickNote() tela.Node { return Text("Pick a note") }

func Note() tela.Node {
	id := router.UseParams()["id"]
	nav := router.UseNavigate() // To, Replace, Back, Forward, CanGoBack
	return Div(Text("Note "+id),
		Button(OnClick(func() { nav.To("../" + id + "1") }), Text("Next")))
}
```

Relative paths start at the route they are in; `..` goes up one. The query is `router.UseLocation().Values()`. Alt+Left, Alt+Right and the mouse's side buttons already work.

## Sign-in (`tela/oauth`)

OAuth 2.0 with PKCE through the system browser; the tokens are kept in the OS's secure storage.

```go
package shell

import (
	"context"
	"net/http"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/oauth"
)

var github = oauth.Config{
	ClientID: "Iv1.0123456789abcdef", // a public client: no secret
	AuthURL:  "https://github.com/login/oauth/authorize",
	TokenURL: "https://github.com/login/oauth/access_token",
	Scopes:   []string{"read:user"},
}

func Account() tela.Node {
	acct := oauth.UseSession(github)
	switch acct.Status {
	case oauth.Loading:
		return Text("")
	case oauth.SignedIn: // acct.Err: the tokens could not be stored
		return Div(Profile{acct.Session()}, Button(OnClick(acct.SignOut), Text("Sign out")))
	case oauth.SigningIn:
		return Div(Text("Waiting for the browser"), Button(OnClick(acct.Cancel), Text("Cancel")))
	}
	return Div(
		If(acct.Err != nil, P(Text("Could not sign in"))),
		Button(OnClick(acct.SignIn), Text("Sign in with GitHub")))
}

type Profile struct{ Session *oauth.Session }

func (p Profile) Build() tela.Node {
	status := tela.UseAsync(func(ctx context.Context) (string, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/user", nil)
		if err != nil {
			return "", err
		}
		res, err := p.Session.Client(ctx).Do(req) // sends and refreshes the token
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		return res.Status, nil
	}, tela.Once)
	return P(Text(status.Data))
}
```

OpenID Connect: `Issuer: "https://…"` replaces the URLs. Tests use `oauth/oauthtest`.

## Updates (`tela/update`)

Publish with `tela update keygen`, `tela package`, `tela update manifest` (`-patches 3` for delta updates) and `tela update sign`. The app checks, downloads and applies:

```go
package shell

import (
	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/update"
)

var updates = update.Config{
	URL:        "https://example.com/notes/manifest.json",
	PublicKeys: []update.PublicKey{"the key that tela update keygen printed"},
}

func UpdateBanner() tela.Node {
	up := update.UseUpdate(updates) // once per app
	if up.Status != update.Ready {
		return nil // Update may be nil
	}
	return Div(Class("flex items-center gap-3 p-2"),
		Textf("Version %s is ready.", up.Update.Version),
		Button(OnClick(up.Restart), Text("Restart")))
}
```

`Failed` with `update.ErrManaged` or `update.ErrNotInstalled` (`go run`, a package manager) is nothing to show.

## Search as the user types, and asking before closing

`tela.UseDebounced` gives a value once it stops changing, on the app's clock (a test calls `app.Advance`). `tela.UseCloseRequest` runs when the user asks to close the window: `PreventDefault`, ask, then `Destroy`.

```go
package shell

import (
	"context"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

func Editor() tela.Node {
	query, setQuery := tela.UseState("")
	settled := tela.UseDebounced(query, 300*time.Millisecond)
	found := tela.UseAsync(func(ctx context.Context) (int, error) {
		return len(settled), nil // the search
	}, settled) // one per pause, not one per key

	dirty, setDirty := tela.UseState(false)
	closing, setClosing := tela.UseState((*tela.WindowHandle)(nil))
	tela.UseCloseRequest(func(e tela.CloseRequestEvent) {
		if dirty {
			e.PreventDefault()
			setClosing.Set(&e.Window)
		}
	})

	open := closing != nil
	return Div(
		Input(AriaLabel("Search"), Value(query), OnChange(func(e tela.ChangeEvent) { setQuery.Set(e.Value) })),
		Textf("%d results", found.Data),
		Textarea(AriaLabel("Note"), OnChange(func(tela.ChangeEvent) { setDirty.Set(true) })),
		kit.Dialog{Title: "Discard the changes?", Open: &open,
			OnOpenChange: func(bool) { setClosing.Set(nil) },
			Children: Button(OnClick(func() { closing.Destroy() }), Text("Discard"))})
}
```
