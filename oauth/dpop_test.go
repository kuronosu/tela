package oauth_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/oauth"
)

// checkProof verifies a DPoP proof as RFC 9449 §4.3 says a server must,
// except for what only the server knows, and returns its claims and the
// thumbprint of its key.
func checkProof(proof string) (claims map[string]any, jkt string, err error) {
	parts := strings.Split(proof, ".")
	if len(parts) != 3 {
		return nil, "", errors.New("not a JWT")
	}
	dec := base64.RawURLEncoding.DecodeString
	head, err1 := dec(parts[0])
	body, err2 := dec(parts[1])
	sig, err3 := dec(parts[2])
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, "", err
	}
	var h struct {
		Typ, Alg string
		JWK      map[string]string
	}
	if err := errors.Join(json.Unmarshal(head, &h), json.Unmarshal(body, &claims)); err != nil {
		return nil, "", err
	}
	if h.Typ != "dpop+jwt" || h.Alg != "ES256" || h.JWK["kty"] != "EC" || h.JWK["crv"] != "P-256" || h.JWK["d"] != "" {
		return nil, "", fmt.Errorf("bad header %s", head)
	}
	x, err1 := dec(h.JWK["x"])
	y, err2 := dec(h.JWK["y"])
	if err := errors.Join(err1, err2); err != nil || len(sig) != 64 {
		return nil, "", fmt.Errorf("bad key or signature: %v, %d bytes", err, len(sig))
	}
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, sum[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return nil, "", errors.New("bad signature")
	}
	for _, name := range []string{"jti", "htm", "htu", "iat"} {
		if claims[name] == nil {
			return nil, "", fmt.Errorf("no %s", name)
		}
	}
	tp := sha256.Sum256([]byte(`{"crv":"P-256","kty":"EC","x":"` + h.JWK["x"] + `","y":"` + h.JWK["y"] + `"}`))
	return claims, base64.RawURLEncoding.EncodeToString(tp[:]), nil
}

// The example proof of RFC 9449 §4.1 passes the check that the fake server
// makes of the app's.
func TestDPoPCheckOfRFCExample(t *testing.T) {
	const proof = "eyJ0eXAiOiJkcG9wK2p3dCIsImFsZyI6IkVTMjU2IiwiandrIjp7Imt0eSI6IkVDIiwieCI6Imw4dEZyaHgtMzR0VjNoUklDUkRZOXpDa0RscEJoRjQyVVFVZldWQVdCRnMiLCJ5IjoiOVZFNGpmX09rX282NHpiVFRsY3VOSmFqSG10NnY5VERWclUwQ2R2R1JEQSIsImNydiI6IlAtMjU2In19." +
		"eyJqdGkiOiItQndDM0VTYzZhY2MybFRjIiwiaHRtIjoiUE9TVCIsImh0dSI6Imh0dHBzOi8vc2VydmVyLmV4YW1wbGUuY29tL3Rva2VuIiwiaWF0IjoxNTYyMjYyNjE2fQ." +
		"2-GxA6T8lP4vfrg8v-FdWP0A0zdrj8igiMLvqRMUvwnQg4PtFLbdLXiOSsX0x7NVY-FNyJK70nfbV37xRZT3Lg"
	c, jkt, err := checkProof(proof)
	if err != nil || c["htu"] != "https://server.example.com/token" || jkt != "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I" {
		t.Fatalf("claims %v, jkt %s, %v", c, jkt, err)
	}
}

// dpopServer puts DPoP in front of the fake server: the token and revocation
// endpoints and an API of its own, which bind the tokens to the proofs' key.
type dpopServer struct {
	t   *testing.T
	w   *world
	url string

	mu         sync.Mutex
	nonce      string            // that the token and revocation endpoints want, "" for none
	apiNonce   string            // that the API wants
	bound      map[string]string // token: thumbprint
	jtis       map[string]bool
	algs       []string // of the metadata
	codeJKT    string   // the dpop_jkt of the authorization request
	refused    int      // requests answered use_dpop_nonce
	revokes    int
	lastBody   string
	lastTokens []string // the access tokens issued
}

func newDPoPServer(t *testing.T, w *world) *dpopServer {
	d := &dpopServer{t: t, w: w, bound: map[string]string{}, jtis: map[string]bool{}, algs: []string{"ES256"}}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", d.token)
	mux.HandleFunc("/revoke", d.revoke)
	mux.HandleFunc("/api", d.api)
	mux.HandleFunc("/.well-known/oauth-authorization-server", d.metadata)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	d.url = ts.URL
	w.cfg.DPoP = true
	w.cfg.TokenURL, w.cfg.RevokeURL = d.url+"/token", d.url+"/revoke"
	browser := w.srv.Browser()
	w.cfg.Open = func(u string) error {
		p, err := url.Parse(u)
		if err != nil {
			return err
		}
		d.mu.Lock()
		d.codeJKT = p.Query().Get("dpop_jkt")
		d.mu.Unlock()
		return browser(u)
	}
	return d
}

// proof checks the proof of r and returns its key's thumbprint; d.mu is held.
func (d *dpopServer) proof(r *http.Request, nonce, access string) (jkt string, nonceOK bool) {
	if n := len(r.Header.Values("DPoP")); n != 1 {
		d.t.Errorf("%s: %d DPoP headers", r.URL.Path, n)
		return "", true
	}
	c, jkt, err := checkProof(r.Header.Get("DPoP"))
	if err != nil {
		d.t.Errorf("%s: proof: %v", r.URL.Path, err)
		return "", true
	}
	if c["htm"] != r.Method || c["htu"] != d.url+r.URL.Path {
		d.t.Errorf("%s %s: proof of %v %v", r.Method, r.URL, c["htm"], c["htu"])
	}
	if iat, _ := c["iat"].(float64); time.Since(time.Unix(int64(iat), 0)).Abs() > time.Minute {
		d.t.Errorf("proof issued at %v", c["iat"])
	}
	jti, _ := c["jti"].(string)
	if d.jtis[jti] {
		d.t.Errorf("%s: a proof used twice", r.URL.Path)
	}
	d.jtis[jti] = true
	want := ""
	if access != "" {
		sum := sha256.Sum256([]byte(access))
		want = base64.RawURLEncoding.EncodeToString(sum[:])
	}
	if got, _ := c["ath"].(string); got != want {
		d.t.Errorf("%s: ath %q, want %q", r.URL.Path, got, want)
	}
	got, _ := c["nonce"].(string)
	return jkt, got == nonce
}

// forward sends the form of r to the fake server and returns its answer.
func (d *dpopServer) forward(r *http.Request, path string) (int, []byte) {
	resp, err := http.PostForm(d.w.srv.URL+path, r.PostForm)
	if err != nil {
		d.t.Error(err)
		return http.StatusBadGateway, nil
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

// wantsNonce answers as an authorization server that wants another nonce.
func (d *dpopServer) wantsNonce(w http.ResponseWriter) {
	d.refused++
	w.Header().Set("DPoP-Nonce", d.nonce)
	w.WriteHeader(http.StatusBadRequest)
	_, _ = io.WriteString(w, `{"error":"use_dpop_nonce"}`)
}

func (d *dpopServer) token(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	_ = r.ParseForm()
	jkt, ok := d.proof(r, d.nonce, "")
	if !ok {
		d.wantsNonce(w)
		return
	}
	// The code and the refresh token are bound to the key.
	if r.PostForm.Get("grant_type") == "authorization_code" && d.codeJKT != jkt {
		d.t.Errorf("dpop_jkt %q, the proof's key is %q", d.codeJKT, jkt)
	}
	if rt := r.PostForm.Get("refresh_token"); rt != "" && d.bound[rt] != "" && d.bound[rt] != jkt {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
		return
	}
	status, body := d.forward(r, "/token")
	var m map[string]any
	if json.Unmarshal(body, &m) == nil && status == http.StatusOK {
		at, rt := m["access_token"].(string), m["refresh_token"].(string)
		d.bound[at], d.bound[rt] = jkt, jkt
		d.lastTokens = append(d.lastTokens, at)
		m["token_type"] = "DPoP"
		body, _ = json.Marshal(m)
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (d *dpopServer) revoke(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	_ = r.ParseForm()
	jkt, ok := d.proof(r, d.nonce, "")
	if !ok {
		d.wantsNonce(w)
		return
	}
	if jkt != d.bound[r.PostForm.Get("token")] {
		d.t.Error("revocation with another key")
	}
	d.revokes++
	status, body := d.forward(r, "/revoke")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (d *dpopServer) api(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	access, ok := strings.CutPrefix(r.Header.Get("Authorization"), "DPoP ")
	if !ok {
		d.t.Errorf("Authorization %q", r.Header.Get("Authorization"))
	}
	jkt, nonceOK := d.proof(r, d.apiNonce, access)
	if d.apiNonce != "" {
		w.Header().Set("DPoP-Nonce", d.apiNonce)
	}
	if !nonceOK {
		d.refused++
		w.Header().Set("WWW-Authenticate", `DPoP error="use_dpop_nonce", error_description="nonce"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// The fake server says whether the token is still valid.
	req, _ := http.NewRequest("GET", d.w.srv.ResourceURL(), nil)
	req.Header.Set("Authorization", "Bearer "+access)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		d.t.Error(err)
		return
	}
	resp.Body.Close()
	if d.bound[access] != jkt || resp.StatusCode != http.StatusOK {
		w.Header().Set("WWW-Authenticate", `DPoP error="invalid_token"`)
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	d.lastBody = string(body)
}

func (d *dpopServer) metadata(w http.ResponseWriter, _ *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"issuer":                            d.url,
		"authorization_endpoint":            d.w.srv.URL + "/authorize",
		"token_endpoint":                    d.url + "/token",
		"dpop_signing_alg_values_supported": d.algs,
	})
}

func (d *dpopServer) set(f func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f()
}

// apiStatus sends a request with s's client and returns the status.
func apiStatus(t *testing.T, s *oauth.Session, method, url string, body io.Reader) int {
	t.Helper()
	status, err := call(func() (int, error) {
		req, err := http.NewRequest(method, url, body)
		if err != nil {
			return 0, err
		}
		resp, err := s.Client(ctx(t)).Do(req)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		return resp.StatusCode, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return status
}

func TestDPoP(t *testing.T) {
	w := newWorld(t)
	d := newDPoPServer(t, w)
	d.nonce, d.apiNonce = "as-1", "rs-1"
	s := w.session()
	if err := bg(func() error { return s.SignIn(ctx(t)) }); err != nil {
		t.Fatal(err)
	}
	tok, ok := w.stored()
	if !ok || tok.TokenType != "DPoP" || d.refused != 1 {
		t.Fatalf("stored %v, type %q, %d nonce refusals", ok, tok.TokenType, d.refused)
	}
	if b, _ := w.app.StoredSecret(w.cfg.SecretName); !strings.Contains(string(b), `"dpop_key":`) {
		t.Fatal("the key is not stored with the tokens")
	}

	// The API asks for its nonce, and then for another; bodies are sent again.
	if got := apiStatus(t, s, "POST", d.url+"/api?q=1", strings.NewReader("one")); got != 200 || d.lastBody != "one" || d.refused != 2 {
		t.Fatalf("status %d, body %q, %d refusals", got, d.lastBody, d.refused)
	}
	d.set(func() { d.apiNonce = "rs-2" })
	if got := apiStatus(t, s, "GET", d.url+"/api", nil); got != 200 || d.refused != 3 {
		t.Fatalf("status %d, %d refusals", got, d.refused)
	}
	// A body that cannot be read again is refused once, and costs no refresh.
	d.set(func() { d.apiNonce = "rs-3" })
	once := struct{ io.Reader }{strings.NewReader("two")}
	if got := apiStatus(t, s, "POST", d.url+"/api", once); got != 401 {
		t.Fatalf("status %d for a body that cannot be read again", got)
	}
	if got := apiStatus(t, s, "POST", d.url+"/api", strings.NewReader("three")); got != 200 || d.lastBody != "three" {
		t.Fatalf("status %d, body %q", got, d.lastBody)
	}
	if n := w.srv.Calls("refresh_token"); n != 0 {
		t.Fatalf("%d refreshes for a nonce", n)
	}

	// Another run of the app has the key, and refreshes with it.
	w.srv.ExpireAccessTokens()
	s = w.session()
	d.set(func() { d.nonce = "as-2" })
	if got := apiStatus(t, s, "POST", d.url+"/api", strings.NewReader("four")); got != 200 || d.lastBody != "four" {
		t.Fatalf("after expiry: status %d, body %q", got, d.lastBody)
	}
	if n := w.srv.Calls("refresh_token"); n != 1 {
		t.Fatalf("%d refreshes", n)
	}
	if tok, _ := w.stored(); tok.TokenType != "DPoP" || len(d.lastTokens) != 2 || tok.AccessToken != d.lastTokens[1] {
		t.Fatalf("the refreshed token is not the stored one")
	}

	if err := bg(func() error { return s.SignOut(ctx(t)) }); err != nil {
		t.Fatal(err)
	}
	if d.revokes != 2 {
		t.Fatalf("%d revocations", d.revokes)
	}
}

func TestDPoPDevice(t *testing.T) {
	w := newWorld(t)
	d := newDPoPServer(t, w)
	s := w.session()
	if err := bg(func() error { return s.DeviceSignIn(ctx(t), nil) }); err != nil {
		t.Fatal(err)
	}
	if got := apiStatus(t, s, "GET", d.url+"/api", nil); got != 200 {
		t.Fatalf("status %d", got)
	}
}

// Tokens of before Config.DPoP are bound at their first refresh.
func TestDPoPTurnedOnLater(t *testing.T) {
	w := newWorld(t)
	s := w.session()
	if err := bg(func() error { return s.SignIn(ctx(t)) }); err != nil {
		t.Fatal(err)
	}
	d := newDPoPServer(t, w)
	w.cfg.RefreshMargin = 2 * time.Hour // every token is about to expire
	s = w.session()
	got, err := call(func() (oauth.Token, error) { return s.Token(ctx(t)) })
	if err != nil || got.TokenType != "DPoP" || len(d.lastTokens) != 1 {
		t.Fatalf("Token = %q, %v", got.TokenType, err)
	}
}

// A server that does not bind the tokens fails the sign-in, and a session from
// before Config.DPoP ends at its first refresh. Neither leaves a token alive.
func TestDPoPServerWithoutIt(t *testing.T) {
	const why = "leave DPoP off"
	w := newWorld(t)
	before := w.session()
	if err := bg(func() error { return before.SignIn(ctx(t)) }); err != nil {
		t.Fatal(err)
	}
	w.cfg.DPoP, w.cfg.RefreshMargin = true, 2*time.Hour // the token is about to expire
	s := w.session()
	got, err := call(func() (oauth.Token, error) { return s.Token(ctx(t)) })
	if !errors.Is(err, oauth.ErrSignedOut) || !strings.Contains(err.Error(), why) || got.AccessToken != "" {
		t.Fatalf("Token = %v, %v", got, err)
	}
	for name, sign := range map[string]func() error{
		"SignIn":       func() error { return s.SignIn(ctx(t)) },
		"DeviceSignIn": func() error { return s.DeviceSignIn(ctx(t), nil) },
	} {
		if err := bg(sign); err == nil || !strings.Contains(err.Error(), why) {
			t.Fatalf("%s = %v", name, err)
		}
	}
	if tok, ok := w.stored(); ok {
		t.Errorf("stored %q", tok.TokenType)
	}
	if n := w.srv.RevokeRequests(); n != 2*3 {
		t.Errorf("%d revocations, want the two tokens of each answer", n)
	}
}

func TestDPoPRefused(t *testing.T) {
	w := newWorld(t)
	d := newDPoPServer(t, w)
	d.algs = []string{"RS256", "PS256"}
	w.cfg.Issuer, w.cfg.TokenURL, w.cfg.RevokeURL = d.url, "", ""
	w.cfg.Open = func(string) error { t.Error("the browser was opened"); return nil }
	s := w.session()
	err := bg(func() error { return s.SignIn(ctx(t)) })
	if err == nil || !strings.Contains(err.Error(), "accepts only RS256, PS256") {
		t.Fatalf("SignIn = %v", err)
	}

	// A DPoP token that was not asked for.
	w = newWorld(t)
	ts := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(rw, `{"access_token":"a","token_type":"DPoP"}`)
	}))
	t.Cleanup(ts.Close)
	w.cfg.TokenURL = ts.URL
	s = w.session()
	err = bg(func() error { return s.SignIn(ctx(t)) })
	if err == nil || !strings.Contains(err.Error(), "set Config.DPoP") {
		t.Fatalf("SignIn = %v", err)
	}
}
