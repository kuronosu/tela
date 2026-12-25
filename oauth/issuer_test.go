package oauth_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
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
