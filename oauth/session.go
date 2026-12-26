package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/kuronosu/tela/desktop"
)

// Session is one account of a [Config]: its tokens, in memory and in the
// secure storage, and the calls that sign in, use and forget them. It is
// safe for concurrent use. Make one per Config.SecretName (two Sessions of
// the same secret do not see each other's changes); components get theirs
// from [UseSession], through [State.Session].
type Session struct {
	cfg Config

	// storeMu is held to write the secure storage, and taken before mu.
	storeMu sync.Mutex

	mu     sync.Mutex // held while the OS asks the user to unlock the stored tokens
	loaded bool
	tok    *Token
	gen    int // changes whenever the account does, so a late refresh is dropped
	flight *flight
	// storeErr is why the secure storage does not have the tokens of the
	// sign-in, or the refresh token the server rotated to.
	storeErr error
	// refused is an access token that a server answered 401 to right after it
	// was issued: another one would not change its mind.
	refused string

	nonceMu sync.Mutex
	nonces  map[string]string // the DPoP-Nonce of each server

	// listenMu is one of its own for the UI thread, which must not wait for
	// the user as mu may.
	listenMu  sync.Mutex
	listeners []func(signedIn bool, storeErr error)
}

// flight is one refresh in progress, shared by the callers that wait for
// it.
type flight struct {
	done chan struct{}
	tok  Token
	err  error
}

// New returns the Session of cfg. It reports a Config that cannot work
// (a missing client ID, an http endpoint) as a panic with the fix, like the
// other constructors of Tela.
func New(cfg Config) *Session {
	if err := cfg.validate(); err != nil {
		panic(err.Error())
	}
	return &Session{cfg: cfg}
}

// refreshTimeout bounds one refresh request: it is shared, so the
// context of one caller does not govern it.
const refreshTimeout = 30 * time.Second

// SignedIn reports whether the session holds tokens, loading them from the
// secure storage the first time. It does not contact the server: an access
// token that has expired counts, since Token refreshes it. The error is
// the secure storage's (desktop.ErrSecretCanceled when the user dismissed
// the unlock prompt; ask again later).
//
// True with an error says that the tokens of the sign-in, or a new refresh
// token that a refresh got, could not be stored: the session works while the
// app runs, and the next start would have to sign in again. A later refresh
// that is stored clears it.
func (s *Session) SignedIn(ctx context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.loadLocked(); err != nil {
		return false, err
	}
	if s.tok == nil {
		return false, nil
	}
	return true, s.storeErr
}

// loadLocked reads the stored tokens once. A desktop without secure
// storage works with the tokens in memory only.
func (s *Session) loadLocked() error {
	if s.loaded {
		return nil
	}
	b, err := secret(s.cfg.secretName())
	switch {
	case errors.Is(err, desktop.ErrSecretNotFound), errors.Is(err, desktop.ErrUnsupported):
		s.loaded = true
		return nil
	case err != nil:
		return fmt.Errorf("oauth: reading the stored tokens: %w", err)
	}
	s.loaded = true
	var st storedToken
	if json.Unmarshal(b, &st) != nil || st.AccessToken == "" {
		return nil // not ours, or damaged: signed out, and the next sign-in replaces it
	}
	if st.DPoPKey != nil || st.TokenType == "DPoP" {
		if st.key, err = parseDPoPKey(st.DPoPKey); err != nil {
			return nil // the tokens are of no use without it
		}
	}
	s.tok = &st.Token
	return nil
}

// storedToken is the secret: the token, and the key it is bound to.
type storedToken struct {
	Token
	DPoPKey []byte `json:"dpop_key,omitempty"`
}

// Replaced in tests.
var secret, setSecret = desktop.Secret, desktop.SetSecret

// save makes the secure storage hold what the session has now: its tokens, or
// nothing. That is what the last of several calls leaves, whatever each was
// for: a refresh that ends during a sign-out does not store its tokens again.
func (s *Session) save() error {
	s.storeMu.Lock()
	defer s.storeMu.Unlock()
	s.mu.Lock()
	t := s.tok // replaced, never changed
	s.mu.Unlock()
	if t == nil {
		if err := desktop.DeleteSecret(s.cfg.secretName()); err != nil {
			return fmt.Errorf("oauth: deleting the stored tokens: %w", err)
		}
		return nil
	}
	st := storedToken{Token: *t}
	if t.key != nil {
		var err error
		if st.DPoPKey, err = t.key.priv.Bytes(); err != nil {
			return fmt.Errorf("oauth: storing the DPoP key: %w", err)
		}
	}
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := setSecret(s.cfg.secretName(), b); err != nil {
		return fmt.Errorf("oauth: storing the tokens: %w", err)
	}
	return nil
}

// signedIn replaces the account's tokens after a sign-in. The tokens stay
// in memory when they cannot be stored; the error says so.
func (s *Session) signedIn(t Token) error {
	s.mu.Lock()
	s.loaded = true
	s.tok = &t
	s.gen++
	gen := s.gen
	s.storeErr, s.refused = nil, ""
	s.mu.Unlock()
	err := s.save()
	s.notify(true, nil)
	s.noteStored(gen, true, err)
	return err
}

// Token returns an access token that is valid now and for the refresh
// margin, refreshing it first if it is not (one of TokenType "DPoP", of
// Config.DPoP, works only through [Session.Client]). It returns
// [ErrSignedOut] when there is none to refresh or the server refused to (the
// stored tokens are then deleted). It blocks while the secure storage asks
// the user to unlock it and while the server answers; call it from a
// goroutine (the transport of [Session.Client] does).
func (s *Session) Token(ctx context.Context) (Token, error) {
	s.mu.Lock()
	if err := s.loadLocked(); err != nil {
		s.mu.Unlock()
		return Token{}, err
	}
	t := s.tok
	if t == nil {
		s.mu.Unlock()
		return Token{}, ErrSignedOut
	}
	if t.Valid(s.cfg.margin()) {
		out := *t
		s.mu.Unlock()
		return out, nil
	}
	if t.RefreshToken == "" {
		if t.expired() {
			s.dropExpiredLocked()
			s.mu.Unlock()
			return Token{}, fmt.Errorf("%w: the access token expired and there is no refresh token", ErrSignedOut)
		}
		out := *t
		s.mu.Unlock()
		return out, nil
	}
	f := s.refreshLocked(*t)
	old := *t
	s.mu.Unlock()

	select {
	case <-f.done:
	case <-ctx.Done():
		return Token{}, ctx.Err()
	}
	if f.err != nil && !errors.Is(f.err, ErrSignedOut) && old.Valid(0) {
		return old, nil // the server is out of reach, and the token still works
	}
	return f.tok, f.err
}

// refreshLocked returns the refresh in progress, starting one of old if
// there is none.
func (s *Session) refreshLocked(old Token) *flight {
	if s.flight == nil {
		s.flight = &flight{done: make(chan struct{})}
		go s.refresh(s.flight, old, s.gen)
	}
	return s.flight
}

// renew returns a token to send a request again with, after the server
// answered 401 to rejected, which the account of generation gen had: the one
// the session has since then, or a refreshed one. It reports false when
// there is none to try.
func (s *Session) renew(ctx context.Context, rejected string, gen int) (Token, bool) {
	s.mu.Lock()
	t := s.tok
	switch {
	case t == nil || s.gen != gen || rejected == s.refused:
		s.mu.Unlock()
		return Token{}, false
	case t.AccessToken != rejected:
		out := *t
		s.mu.Unlock()
		return out, true
	case t.RefreshToken == "":
		s.mu.Unlock()
		return Token{}, false
	}
	f := s.refreshLocked(*t)
	s.mu.Unlock()
	select {
	case <-f.done:
	case <-ctx.Done():
		return Token{}, false
	}
	// A sign-in or a sign-out during the refresh leaves another account's
	// token, or none, which is not for this request.
	return f.tok, f.err == nil && f.tok.AccessToken != rejected && s.generation() == gen
}

// generation changes whenever the account does.
func (s *Session) generation() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gen
}

// refuse notes that a server answered 401 to a token it had just issued.
func (s *Session) refuse(access string) {
	s.mu.Lock()
	s.refused = access
	s.mu.Unlock()
}

// noteStored records whether the secure storage has what the session of
// generation gen has, after writing it failed with err or worked: a refresh
// token that is new and that it does not have is lost with the process. A
// desktop without secure storage keeps nothing, which SignIn has said.
func (s *Session) noteStored(gen int, isNew bool, err error) {
	s.mu.Lock()
	was := s.storeErr
	switch {
	case s.gen != gen:
	case err == nil:
		s.storeErr = nil
	case isNew && !errors.Is(err, desktop.ErrUnsupported):
		s.storeErr = err
	}
	is := s.storeErr
	s.mu.Unlock()
	if is != was {
		s.notify(true, is)
	}
}

// dropExpiredLocked signs out a session whose token expired with no way
// to renew it.
func (s *Session) dropExpiredLocked() {
	s.tok = nil
	s.gen++
	go func() {
		_ = s.save()
		s.notify(false, nil)
	}()
}

// refresh runs one refresh and wakes the callers waiting for it. gen is
// the account's generation it started under.
func (s *Session) refresh(f *flight, old Token, gen int) {
	ctx, cancel := context.WithTimeout(context.Background(), refreshTimeout)
	defer cancel()
	var nt Token
	var err error
	key := old.key
	if key == nil { // Config.DPoP, on tokens from before it
		key, err = s.newKey(ctx)
	}
	if err == nil {
		nt, err = s.tokenRequest(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {old.RefreshToken}}, key)
	}

	var oe *Error
	grantGone := errors.As(err, &oe) && oe.Code == "invalid_grant" || errors.Is(err, errUnbound)
	if err == nil {
		if nt.RefreshToken == "" {
			nt.RefreshToken = old.RefreshToken // not rotated
		}
		if nt.Scope == "" {
			nt.Scope = old.Scope
		}
	}

	s.mu.Lock()
	changed := s.gen != gen
	signedOut := s.tok == nil
	switch {
	case changed: // signed in again or out meanwhile: the result is stale
		if s.tok != nil {
			f.tok = *s.tok
		} else {
			f.err = ErrSignedOut
		}
	case err == nil:
		s.tok = &nt
		f.tok = nt
	case grantGone:
		s.tok = nil
		s.storeErr = nil
		s.gen++
		f.err = fmt.Errorf("%w: refreshing the token: %v", ErrSignedOut, err)
	default:
		f.err = fmt.Errorf("oauth: refreshing the token: %w", err)
	}
	s.flight = nil
	s.mu.Unlock()

	// A rotated refresh token is stored before the callers continue: a
	// crash after the server rotated it must not lose the new one. A
	// failure to store it leaves the tokens in memory, and SignedIn and
	// State.Err say so: the next start would fail with invalid_grant.
	if !changed {
		switch {
		case err == nil:
			s.noteStored(gen, nt.RefreshToken != old.RefreshToken, s.save())
		case grantGone:
			_ = s.save()
			s.notify(false, nil)
		}
	}
	close(f.done)

	// SignOut revoked the tokens it knew, and the server made these after. If
	// somebody signed in since, they stay until they expire: with some servers
	// a revocation ends all that the user gave the app, the new sign-in too.
	if changed && signedOut && err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), refreshTimeout)
		defer cancel()
		_ = s.revokeTokens(ctx, nt) // nobody is left to tell
	}
}

// SignOut forgets the account: the stored tokens are deleted and, when
// Config.RevokeURL is set or the Issuer publishes it, revoked at the server
// (RFC 7009). The local sign out always happens; the error reports a deletion
// that failed or a revocation the server did not accept (the tokens then live
// until they expire). It is fine to call it when signed out.
func (s *Session) SignOut(ctx context.Context) error {
	s.mu.Lock()
	loadErr := s.loadLocked()
	t := s.tok
	s.tok = nil
	s.storeErr, s.refused = nil, ""
	s.gen++
	s.mu.Unlock()

	var errs []error
	if loadErr != nil {
		errs = append(errs, loadErr)
	}
	if err := s.save(); err != nil && !errors.Is(err, desktop.ErrUnsupported) {
		errs = append(errs, err)
	}
	s.notify(false, nil)
	if t != nil {
		if err := s.revokeTokens(ctx, *t); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// revokeTokens revokes t at the server, if it is known to have a place for it.
func (s *Session) revokeTokens(ctx context.Context, t Token) error {
	endpoint, err := s.revokeURL(ctx)
	if endpoint == "" || err != nil {
		return err
	}
	// Revoking the refresh token also ends the access tokens of the
	// grant (RFC 7009 §2.1); the access token is revoked too, for
	// servers that keep them apart.
	if t.RefreshToken != "" {
		err = s.revoke(ctx, endpoint, t.RefreshToken, "refresh_token", t.key)
	}
	if t.AccessToken != "" {
		if aerr := s.revoke(ctx, endpoint, t.AccessToken, "access_token", t.key); t.RefreshToken == "" {
			err = aerr
		}
	}
	return err
}

// revokeURL returns where to revoke a token, "" when the server is not known to
// have a place for it.
func (s *Session) revokeURL(ctx context.Context) (string, error) {
	if s.cfg.RevokeURL != "" || s.cfg.Issuer == "" {
		return s.cfg.RevokeURL, nil
	}
	m, err := s.published(ctx)
	if _, none := errors.AsType[errUnpublished](err); none {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("oauth: revoking the tokens: %w", err)
	}
	return m.RevocationEndpoint, nil
}

// revoke sends one revocation request (RFC 7009 §2.1).
func (s *Session) revoke(ctx context.Context, endpoint, token, hint string, key *dpopKey) error {
	form := url.Values{"token": {token}, "token_type_hint": {hint}, "client_id": {s.cfg.ClientID}}
	if s.cfg.ClientSecret != "" && s.cfg.SecretInBody {
		form.Set("client_secret", s.cfg.ClientSecret)
	}
	if _, err := s.post(ctx, endpoint, form, key); err != nil {
		return fmt.Errorf("oauth: revoking the %s: %w", hint, err)
	}
	return nil
}

// watch calls f, from any goroutine, whenever the session signs in (true)
// or out (false), or what is stored stops or starts being what it has
// (true, with why or nil), until stop is called.
func (s *Session) watch(f func(signedIn bool, storeErr error)) (stop func()) {
	s.listenMu.Lock()
	s.listeners = append(s.listeners, f)
	i := len(s.listeners) - 1
	s.listenMu.Unlock()
	return func() {
		s.listenMu.Lock()
		s.listeners[i] = nil
		s.listenMu.Unlock()
	}
}

func (s *Session) notify(signedIn bool, storeErr error) {
	s.listenMu.Lock()
	ls := slices.Clone(s.listeners)
	s.listenMu.Unlock()
	for _, f := range ls {
		if f != nil {
			f(signedIn, storeErr)
		}
	}
}

// Client returns an HTTP client that sends the access token as a bearer
// token (RFC 6750) in every request, or with its DPoP proof (RFC 9449 §7)
// when it is one of Config.DPoP, refreshing it when it is about to expire. A
// request fails with [ErrSignedOut] when there is no account. ctx bounds the
// client: after it is done every request fails with its error.
//
// A request that the server answers with 401 is sent once more with a
// refreshed token (the server may have revoked the one it had before it
// expired), if its body can be read again: it has none, or has GetBody, as
// those http.NewRequest makes from a bytes.Buffer, bytes.Reader or
// strings.Reader do. When there is no newer token, or the server answers 401
// again, the answer is the server's. An API that asks for a nonce in the DPoP
// proof gets the request once more with it, on the same terms.
//
// The token goes only to https URLs (http to a loopback host is accepted,
// for tests). A redirect to another host does not carry it, nor do those that
// follow. Use the client for the server's API only.
func (s *Session) Client(ctx context.Context) *http.Client {
	base := http.DefaultTransport
	if hc := s.cfg.HTTPClient; hc != nil && hc.Transport != nil {
		base = hc.Transport
	}
	return &http.Client{Transport: &transport{s: s, ctx: ctx, base: base}}
}

type transport struct {
	s    *Session
	ctx  context.Context
	base http.RoundTripper
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	closeBody := func() {
		if req.Body != nil {
			req.Body.Close()
		}
	}
	if err := t.ctx.Err(); err != nil {
		closeBody()
		return nil, err
	}
	if redirectedAway(req) {
		return t.base.RoundTrip(req) // without the token
	}
	if req.URL.Scheme != "https" && !isLoopback(req.URL.Hostname()) {
		closeBody()
		return nil, fmt.Errorf("oauth: refusing to send the access token to %s over plain http; use an https URL", req.URL.Redacted())
	}
	gen := t.s.generation()
	tok, err := t.s.Token(req.Context())
	if err != nil {
		closeBody()
		return nil, err
	}
	resp, err := t.send(req, req.Body, tok)
	if err != nil || resp.StatusCode != http.StatusUnauthorized || nonceAsked(resp) {
		return resp, err
	}
	if req.Body != nil && req.Body != http.NoBody && req.GetBody == nil {
		return resp, nil // the body was read
	}
	tok, ok := t.s.renew(req.Context(), tok.AccessToken, gen)
	if !ok {
		return resp, nil
	}
	body := req.Body
	if req.GetBody != nil {
		if body, err = req.GetBody(); err != nil {
			return resp, nil
		}
	}
	discard(resp)
	resp, err = t.send(req, body, tok)
	if err == nil && resp.StatusCode == http.StatusUnauthorized && !nonceAsked(resp) {
		t.s.refuse(tok.AccessToken)
	}
	return resp, err
}

// send sends a copy of req with body and tok, and another when the API asks for
// a nonce in the proof and the body can be read again.
func (t *transport) send(req *http.Request, body io.ReadCloser, tok Token) (*http.Response, error) {
	asked := "" // the nonce of the refusal: the answer of another request may bring an older one
	for again := true; ; again = false {
		r := req.Clone(req.Context())
		r.Body = body
		if tok.TokenType != "DPoP" { // stored tokens may name none
			r.Header.Set("Authorization", "Bearer "+tok.AccessToken)
			return t.base.RoundTrip(r)
		}
		r.Header.Set("Authorization", "DPoP "+tok.AccessToken)
		used, err := t.s.prove(r, tok.key, asked, tok.AccessToken)
		if err != nil {
			if body != nil {
				body.Close()
			}
			return nil, err
		}
		resp, err := t.base.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		t.s.noteNonce(r.URL, resp.Header)
		asked = resp.Header.Get("DPoP-Nonce")
		if !again || !nonceAsked(resp) || asked == "" || asked == used {
			return resp, nil
		}
		if req.GetBody != nil {
			if body, err = req.GetBody(); err != nil {
				return resp, nil
			}
		} else if body != nil && body != http.NoBody {
			return resp, nil // the body was read
		}
		discard(resp)
	}
}

// redirectedAway reports whether the redirects that led to req left the host
// of the first request. When they came back to it, req is still what another
// host asked for.
func redirectedAway(req *http.Request) bool {
	for req.Response != nil {
		from := req.Response.Request
		if from == nil || !sameOrigin(from.URL, req.URL) {
			return true
		}
		req = from
	}
	return false
}

// sameOrigin reports whether b is a redirect that stays on a's host and
// does not downgrade it.
func sameOrigin(a, b *url.URL) bool {
	if a.Hostname() != b.Hostname() || a.Port() != b.Port() {
		return false
	}
	return a.Scheme == b.Scheme || (a.Scheme == "http" && b.Scheme == "https")
}
