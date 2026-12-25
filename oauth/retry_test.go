package oauth_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/desktop"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/oauth"
	"github.com/kuronosu/tela/oauth/oauthtest"
	"github.com/kuronosu/tela/telatest"
)

// api is a resource server that refuses the tokens refuse says, and records
// what it was asked.
type api struct {
	*httptest.Server
	mu     sync.Mutex
	refuse func(token string) bool
	bodies []string
	tokens []string
}

func newAPI(t *testing.T, refuse func(string) bool) *api {
	t.Helper()
	a := &api{refuse: refuse}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		a.mu.Lock()
		defer a.mu.Unlock()
		a.bodies = append(a.bodies, string(body))
		a.tokens = append(a.tokens, tok)
		if a.refuse(tok) {
			http.Error(w, "no", http.StatusUnauthorized)
		}
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *api) seen() (bodies, tokens []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.bodies), slices.Clone(a.tokens)
}

// send requests url with c and returns the status.
func send(c *http.Client, method, url string, body io.Reader) (int, error) {
	return call(func() (int, error) {
		req, err := http.NewRequest(method, url, body)
		if err != nil {
			return 0, err
		}
		resp, err := c.Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, nil
	})
}

// A 401 to a token that the session holds as valid is answered with a
// refresh and one more try, with the same body.
func TestRetryAfterUnauthorized(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	first, _ := w.stored()
	a := newAPI(t, func(tok string) bool { return tok == first.AccessToken })

	code, err := send(s.Client(ctx(t)), "POST", a.URL, strings.NewReader("the body"))
	check(t, err)
	bodies, tokens := a.seen()
	if code != 200 || w.srv.Calls("refresh_token") != 1 || !slices.Equal(bodies, []string{"the body", "the body"}) || tokens[0] == tokens[1] {
		t.Errorf("status %d after %d refreshes, bodies %q", code, w.srv.Calls("refresh_token"), bodies)
	}
	if stored, _ := w.stored(); stored.AccessToken != tokens[1] {
		t.Error("the refreshed token was not stored")
	}
}

// A body that cannot be read again is sent once, and the 401 is the answer.
func TestNoRetryWithABodyThatWasRead(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	a := newAPI(t, func(string) bool { return true })

	code, err := send(s.Client(ctx(t)), "POST", a.URL, io.MultiReader(strings.NewReader("once")))
	check(t, err)
	if bodies, _ := a.seen(); code != 401 || len(bodies) != 1 || w.srv.Calls("refresh_token") != 0 {
		t.Errorf("status %d, %d requests, %d refreshes", code, len(bodies), w.srv.Calls("refresh_token"))
	}
}

// A server that answers 401 whatever the token gets one retry, and the token
// it refused when new is not refreshed again.
func TestRetryNeverLoops(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	a := newAPI(t, func(string) bool { return true })
	c := s.Client(ctx(t))

	for i, want := range []int{2, 3, 4} {
		code, err := send(c, "GET", a.URL, nil)
		check(t, err)
		if bodies, _ := a.seen(); code != 401 || len(bodies) != want {
			t.Errorf("request %d: status %d, %d requests in all, want %d", i, code, len(bodies), want)
		}
	}
	if n := w.srv.Calls("refresh_token"); n != 1 {
		t.Errorf("%d refreshes, want 1", n)
	}
}

// When the grant is gone, the answer is the 401 and the session is signed out.
func TestRetryWithARevokedGrant(t *testing.T) {
	w := newWorld(t)
	s := w.signedIn()
	stored, _ := w.stored()
	resp, err := call(func() (*http.Response, error) {
		return http.PostForm(w.cfg.RevokeURL, url.Values{"token": {stored.RefreshToken}, "client_id": {w.cfg.ClientID}})
	})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	a := newAPI(t, func(string) bool { return true })
	code, err := send(s.Client(ctx(t)), "GET", a.URL, nil)
	check(t, err)
	if bodies, _ := a.seen(); code != 401 || len(bodies) != 1 {
		t.Errorf("status %d after %d requests", code, len(bodies))
	}
	if ok, err := call(func() (bool, error) { return s.SignedIn(ctx(t)) }); ok || err != nil {
		t.Errorf("SignedIn: %v, %v", ok, err)
	}
}

// A rotated refresh token that the secure storage does not take is not lost
// silently: the session works, and says so.
func TestRotatedTokenNotStored(t *testing.T) {
	w := newWorld(t, oauthtest.TokenLifetime(time.Hour))
	var clk clock
	oauth.SetNow(t, clk.now)
	s := w.signedIn()
	first, _ := w.stored()

	w.app.FailSecrets(desktop.ErrSecretCanceled)
	clk.advance(2 * time.Hour)
	tok, err := tokenOf(t, s)
	if err != nil || tok.AccessToken == first.AccessToken {
		t.Fatalf("Token: %v", err)
	}
	ok, err := call(func() (bool, error) { return s.SignedIn(ctx(t)) })
	if !ok || !errors.Is(err, desktop.ErrSecretCanceled) {
		t.Errorf("SignedIn: %v, %v; want true and the storage's error", ok, err)
	}

	w.app.FailSecrets(nil)
	clk.advance(2 * time.Hour)
	_, err = tokenOf(t, s)
	check(t, err)
	if ok, err := call(func() (bool, error) { return s.SignedIn(ctx(t)) }); !ok || err != nil {
		t.Errorf("after a refresh that was stored: %v, %v", ok, err)
	}
}

// UseSession puts that error in State.Err, and the account stays signed in.
func TestUseSessionRotatedTokenNotStored(t *testing.T) {
	srv := oauthtest.NewServer()
	t.Cleanup(srv.Close)
	cfg := srv.Config()
	var st oauth.State
	app := telatest.MountFunc(t, func() tela.Node {
		return h.Div(tela.C(sessionView(cfg, func(s oauth.State) { st = s })))
	}, telatest.Timeout(10*time.Second))
	app.Click(telatest.ByRole("button", "Sign in"))
	app.ExpectText("status: signed in")

	app.FailSecrets(desktop.ErrSecretCanceled)
	srv.ExpireAccessTokens()
	code, err := fetch(st.Session().Client(ctx(t)), srv.ResourceURL())
	if err != nil || code != 200 {
		t.Fatalf("%d, %v", code, err)
	}
	app.WaitFor("State.Err", func() bool { return errors.Is(st.Err, desktop.ErrSecretCanceled) })
	if st.Status != oauth.SignedIn {
		t.Errorf("status %v", st.Status)
	}
}
