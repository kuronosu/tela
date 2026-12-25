package oauth_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/oauth"
	"github.com/kuronosu/tela/telatest"
)

// RFC 9207: the redirect's issuer is checked against the one of the metadata
// the server publishes about its authorization endpoint.
func TestSignInIssuer(t *testing.T) {
	const published, none = "published", "none"
	for _, c := range []struct {
		name string
		// metadata is what is at the well-known path: published or none;
		// openid puts it where OpenID Connect does.
		metadata, endpoint string
		openid, supported  bool
		// iss of the redirect, "self" for the server's, "" for none.
		iss, fail string
		refused   bool // the server answers access_denied
	}{
		{name: "its own", metadata: published, supported: true, iss: "self"},
		{name: "another", metadata: published, iss: "https://evil.example", fail: `comes from the issuer "https://evil.example"`},
		{name: "another, OpenID", metadata: published, openid: true, iss: "https://evil.example", fail: "RFC 9207"},
		{name: "another, in an error", metadata: published, iss: "https://evil.example", refused: true, fail: "RFC 9207"},
		{name: "its own, in an error", metadata: published, iss: "self", refused: true, fail: "access_denied"},
		{name: "none, as announced", metadata: published, supported: true, fail: "does not name its issuer"},
		{name: "none, not announced", metadata: published},
		{name: "no metadata", metadata: none, iss: "https://evil.example"},
		{name: "metadata of another endpoint", metadata: published, endpoint: "/other/authorize", supported: true, iss: "https://evil.example"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var exchanged atomic.Int32
			var self string
			mux := http.NewServeMux()
			ts := httptest.NewServer(mux)
			t.Cleanup(ts.Close)
			self = ts.URL
			if c.metadata == published {
				path := "/.well-known/oauth-authorization-server"
				if c.openid {
					path = "/.well-known/openid-configuration"
				}
				endpoint := c.endpoint
				if endpoint == "" {
					endpoint = "/authorize"
				}
				mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
					_ = json.NewEncoder(w).Encode(map[string]any{"issuer": self, "authorization_endpoint": self + endpoint,
						"authorization_response_iss_parameter_supported": c.supported})
				})
			}
			mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
				exchanged.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"access_token":"at","token_type":"Bearer"}`)
			})

			w := newWorld(t)
			w.cfg.AuthURL, w.cfg.TokenURL = self+"/authorize?audience=x", self+"/token"
			w.cfg.Open = func(authURL string) error {
				u, err := url.Parse(authURL)
				if err != nil {
					return err
				}
				q := url.Values{"state": {u.Query().Get("state")}}
				if c.refused {
					q.Set("error", "access_denied")
				} else {
					q.Set("code", "the-code")
				}
				switch c.iss {
				case "":
				case "self":
					q.Set("iss", self)
				default:
					q.Set("iss", c.iss)
				}
				redirect := u.Query().Get("redirect_uri") + "?" + q.Encode()
				go func() {
					if resp, err := http.Get(redirect); err == nil {
						resp.Body.Close()
					}
				}()
				return nil
			}
			err := bg(func() error { return w.session().SignIn(ctx(t)) })
			switch {
			case c.fail == "":
				if err != nil || exchanged.Load() != 1 {
					t.Errorf("SignIn: %v, %d exchanges", err, exchanged.Load())
				}
			case err == nil || !strings.Contains(err.Error(), c.fail):
				t.Errorf("SignIn: %v, want an error with %q", err, c.fail)
			case exchanged.Load() != 0:
				t.Error("the code was exchanged")
			}
		})
	}
}

// With an Issuer alone, every flow finds its endpoints, and the metadata is read
// once, by whichever session.
func TestIssuerEndpoints(t *testing.T) {
	w := newWorld(t)
	var reads atomic.Int32
	w.cfg.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if strings.HasPrefix(r.URL.Path, "/.well-known/") {
			reads.Add(1)
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	w.cfg.Issuer, w.cfg.AuthURL, w.cfg.TokenURL, w.cfg.DeviceURL, w.cfg.RevokeURL = w.srv.URL, "", "", "", ""
	s := w.session()
	if err := bg(func() error { return s.SignIn(ctx(t)) }); err != nil {
		t.Fatal(err)
	}
	w.srv.ExpireAccessTokens()
	if status, err := fetch(s.Client(ctx(t)), w.srv.ResourceURL()); err != nil || status != http.StatusOK || w.srv.Calls("refresh_token") != 1 {
		t.Errorf("after a refresh: %d, %v", status, err)
	}
	if err := bg(func() error { return s.SignOut(ctx(t)) }); err != nil || w.srv.RevokeRequests() == 0 {
		t.Errorf("SignOut: %v, %d revocations", err, w.srv.RevokeRequests())
	}
	other := w.session()
	if err := bg(func() error { return other.DeviceSignIn(ctx(t), nil) }); err != nil {
		t.Error(err)
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("the metadata was read %d times, want 1", n)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The document of an issuer with a path, at either of its places, and what is
// not taken for it.
func TestIssuerDocument(t *testing.T) {
	const oauthPlace, openIDPlace = "/.well-known/oauth-authorization-server/realms/acme", "/realms/acme/.well-known/openid-configuration"
	doc := func(issuer, token string) string {
		return `{"issuer":"` + issuer + `","authorization_endpoint":"SELF/authorize","token_endpoint":"` + token + `","authorization_response_iss_parameter_supported":true}`
	}
	good := doc("SELF/realms/acme", "SELF/token")
	for _, c := range []struct {
		name   string
		docs   map[string]string
		change func(*oauth.Config)
		iss    string // of the redirect
		fail   string
	}{
		{name: "OAuth", docs: map[string]string{oauthPlace: good}, iss: "SELF/realms/acme"},
		{name: "OpenID", docs: map[string]string{openIDPlace: good}, iss: "SELF/realms/acme"},
		{name: "the first is of another", docs: map[string]string{oauthPlace: doc("SELF", "SELF/token"), openIDPlace: good}, iss: "SELF/realms/acme"},
		{name: "none", fail: "needs Config.AuthURL, and there is no metadata of the issuer"},
		{name: "a final slash", docs: map[string]string{openIDPlace: doc("SELF/realms/acme/", "SELF/token")}, fail: `it is of the issuer "SELF/realms/acme/"`},
		{name: "a token endpoint in the clear", docs: map[string]string{openIDPlace: doc("SELF/realms/acme", "http://example.com/t")}, fail: "must be an https URL"},
		{name: "no JSON", docs: map[string]string{openIDPlace: "<html>"}, fail: "letter by letter"},
		{name: "no token endpoint", docs: map[string]string{openIDPlace: doc("SELF/realms/acme", "")}, fail: "publishes no token_endpoint"},
		{name: "the redirect names another", docs: map[string]string{openIDPlace: good}, iss: "https://evil.example", fail: "RFC 9207"},
		{name: "the redirect names none", docs: map[string]string{openIDPlace: good}, fail: "does not name its issuer"},
		{name: "the app's wins", docs: map[string]string{openIDPlace: doc("SELF/realms/acme", "SELF/other")}, iss: "SELF/realms/acme",
			change: func(c *oauth.Config) { c.TokenURL = strings.TrimSuffix(c.Issuer, "/realms/acme") + "/token" }},
		{name: "no document, the app's endpoints", iss: "SELF/realms/acme", change: ownEndpoints},
		{name: "no document, another issuer", iss: "https://evil.example", fail: "RFC 9207", change: ownEndpoints},
		{name: "no document, no iss", change: ownEndpoints},
	} {
		t.Run(c.name, func(t *testing.T) {
			var self string
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/token" {
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"access_token":"at","token_type":"Bearer"}`)
				} else if d, ok := c.docs[r.URL.Path]; ok {
					_, _ = io.WriteString(w, strings.ReplaceAll(d, "SELF", self))
				} else {
					http.NotFound(w, r)
				}
			}))
			defer ts.Close()
			self = ts.URL
			w := newWorld(t)
			w.cfg = oauth.Config{ClientID: "id", SecretName: "issuer-test", Issuer: self + "/realms/acme", HTTPClient: &http.Client{},
				Open: func(authURL string) error {
					u, err := url.Parse(authURL)
					if err != nil || u.Path != "/authorize" {
						t.Errorf("the browser was sent to %s", authURL)
					}
					q := url.Values{"state": {u.Query().Get("state")}, "code": {"c"}}
					if c.iss != "" {
						q.Set("iss", strings.ReplaceAll(c.iss, "SELF", self))
					}
					go func() {
						if resp, err := http.Get(u.Query().Get("redirect_uri") + "?" + q.Encode()); err == nil {
							resp.Body.Close()
						}
					}()
					return nil
				}}
			if c.change != nil {
				c.change(&w.cfg)
			}
			s := w.session()
			err := bg(func() error { return s.SignIn(ctx(t)) })
			if fail := strings.ReplaceAll(c.fail, "SELF", self); fail == "" && err != nil || fail != "" && (err == nil || !strings.Contains(err.Error(), fail)) {
				t.Errorf("SignIn: %v, want %q", err, fail)
			}
			if err != nil {
				return
			}
			if err := bg(func() error { return s.SignOut(ctx(t)) }); err != nil { // nothing to revoke with
				t.Errorf("SignOut: %v", err)
			}
		})
	}
}

func ownEndpoints(c *oauth.Config) {
	self := strings.TrimSuffix(c.Issuer, "/realms/acme")
	c.AuthURL, c.TokenURL = self+"/authorize", self+"/token"
}

// A document that the server did not give now is asked for again, and meanwhile
// a sign-out says that it revoked nothing.
func TestIssuerAgain(t *testing.T) {
	w := newWorld(t)
	var down atomic.Bool
	down.Store(true)
	w.cfg.HTTPClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if down.Load() {
			return &http.Response{StatusCode: http.StatusTooManyRequests, Body: http.NoBody, Request: r}, nil
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
	w.cfg.Issuer, w.cfg.AuthURL, w.cfg.RevokeURL = w.srv.URL, "", ""
	w.app.SetStoredSecret(w.cfg.SecretName, mustJSON(oauth.Token{AccessToken: "at"}))
	s := w.session()
	if err := bg(func() error { return s.SignIn(ctx(t)) }); err == nil {
		t.Error("signed in with no endpoint")
	}
	if err := bg(func() error { return s.SignOut(ctx(t)) }); err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Errorf("SignOut: %v, want the server's 429", err)
	}
	down.Store(false)
	if err := bg(func() error { return s.SignIn(ctx(t)) }); err != nil {
		t.Error(err)
	}
}

// Those who ask while the issuer does not answer wait for the same request, and
// each no longer than its context.
func TestIssuerSharedWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app := telatest.MountFunc(t, func() tela.Node { return h.Div() })
		cfg := oauth.Config{ClientID: "id", SecretName: "issuer-wait", Issuer: "https://login.example.com",
			HTTPClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				<-r.Context().Done()
				return nil, r.Context().Err()
			})}}
		app.SetStoredSecret(cfg.SecretName, mustJSON(oauth.Token{AccessToken: "at"}))
		sessions := []*oauth.Session{oauth.New(cfg), oauth.New(cfg), oauth.New(cfg)}
		for _, s := range sessions { // before one deletes the token
			if in, err := call(func() (bool, error) { return s.SignedIn(t.Context()) }); !in {
				t.Fatal(err)
			}
		}
		done := make(chan time.Duration)
		begin := time.Now()
		for i, limit := range []time.Duration{time.Minute, time.Minute, 3 * time.Second} {
			go func() {
				c, cancel := context.WithTimeout(t.Context(), limit)
				defer cancel()
				if err := sessions[i].SignOut(c); err == nil {
					t.Error("SignOut says that it revoked the token")
				}
				done <- time.Since(begin)
			}()
		}
		for _, want := range []time.Duration{3 * time.Second, 10 * time.Second, 10 * time.Second} {
			if took := <-done; took != want {
				t.Errorf("a SignOut took %v, want %v", took, want)
			}
		}
	})
}
