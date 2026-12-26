package oauth

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The example values of RFC 9449 §4.1, §6.1 and §7.1.
func TestDPoPExamplesOfRFC9449(t *testing.T) {
	k := &dpopKey{x: "l8tFrhx-34tV3hRICRDY9zCkDlpBhF42UQUfWVAWBFs", y: "9VE4jf_Ok_o64zbTTlcuNJajHmt6v9TDVrU0CdvGRDA"}
	if got, want := k.thumbprint(), "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"; got != want {
		t.Errorf("thumbprint = %s, want %s", got, want)
	}

	real, err := newDPoPKey()
	if err != nil {
		t.Fatal(err)
	}
	p, err := real.proof("GET", "https://resource.example.org/protectedresource", "", "Kz~8mXK1EalYznwH-LC-1fBAo.4Ljp~zsPE_NeO.gxU")
	if err != nil {
		t.Fatal(err)
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.Split(p, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if got, want := c["ath"], "fUHyO2r2Z3DZ53EsNrWBb0xWXoaNy59IiKCAqksmQEo"; got != want {
		t.Errorf("ath = %v, want %s", got, want)
	}
}

func TestDPoPTargetURI(t *testing.T) {
	for _, tt := range []struct{ raw, host, want string }{
		{"https://api.example.com/a%2Fb?q=1#f", "", "https://api.example.com/a%2Fb"},
		{"https://me:pw@api.example.com", "", "https://api.example.com/"},
		{"https://10.0.0.1:8443/v1", "api.example.com", "https://api.example.com/v1"},
	} {
		u, err := url.Parse(tt.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := targetURI(u, tt.host); got != tt.want {
			t.Errorf("targetURI(%q, %q) = %q, want %q", tt.raw, tt.host, got, tt.want)
		}
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// closer is a body whose Close calls f.
type closer struct {
	io.Reader
	f func()
}

func (c closer) Close() error { c.f(); return nil }

// The second try has the nonce of the refusal, though the answer of another
// request has brought an older one since.
func TestDPoPNonceOfTheRefusal(t *testing.T) {
	const endpoint = "https://login.example.com/token"
	u, _ := url.Parse(endpoint)
	key, err := newDPoPKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized} { // of the token endpoint, of an API
		var s *Session
		tries := 0
		old := http.Header{"Dpop-Nonce": {"old"}}
		s = New(Config{ClientID: "x", DPoP: true, HTTPClient: &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
			tries++
			b, _ := base64.RawURLEncoding.DecodeString(strings.Split(r.Header.Get("DPoP"), ".")[1])
			var c struct{ Nonce string }
			_ = json.Unmarshal(b, &c)
			if c.Nonce == "new" {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
			}
			return &http.Response{StatusCode: status, Request: r,
				Header: http.Header{"Dpop-Nonce": {"new"}, "Www-Authenticate": {`DPoP error="use_dpop_nonce"`}},
				Body:   closer{strings.NewReader(`{"error":"use_dpop_nonce"}`), func() { s.noteNonce(u, old) }}}, nil
		})}})
		s.noteNonce(u, old)
		if status == http.StatusBadRequest {
			_, err = s.post(t.Context(), endpoint, url.Values{}, key)
		} else {
			s.loaded, s.tok = true, &Token{AccessToken: "a", TokenType: "DPoP", key: key}
			var resp *http.Response
			if resp, err = s.Client(t.Context()).Get(endpoint); err == nil && resp.StatusCode != http.StatusOK {
				t.Errorf("the API answered %d", resp.StatusCode)
			}
		}
		if err != nil || tries != 2 {
			t.Errorf("%d: %v after %d tries", status, err, tries)
		}
	}
}
