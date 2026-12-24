//go:build !js

package web

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"reflect"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/wire"
)

// Sessions remembers who a client is, or anything else of it that fits in T, in
// a cookie that only the server can read or change. It is for server files.
//
//	type User struct{ ID int64 }
//
//	var sessions = web.Sessions[User]{Keys: []string{os.Getenv("SESSION_KEY")}}
//
//	func init() {
//	    SignIn.Handle(func(ctx context.Context, c Credentials) (Profile, error) {
//	        user, err := db.CheckPassword(ctx, c.Email, c.Password)
//	        if err != nil {
//	            return Profile{}, web.Errorf(web.Unauthorized, "wrong email or password")
//	        }
//	        return user.Profile, sessions.Set(ctx, User{user.ID})
//	    })
//	}
//
// Every method takes the ctx of a call. The cookie is encrypted (AES-256-GCM),
// out of reach of scripts (HttpOnly), sent over https only, except by a browser
// on the server's own computer to localhost, and not sent with what other sites start but for a link
// (SameSite=Lax). In process the app keeps it until it ends, so signing in works
// the same in a desktop program with its own backend and in a test.
//
// Nothing is kept on the server, so a copy of the cookie works until it expires,
// a Clear notwithstanding: to end sessions from the server, put an ID in T and
// look it up in a middleware ([Use]).
type Sessions[T any] struct {
	// Name of the cookie. Default "session". Give each Sessions of a server its
	// own.
	Name string
	// Keys are secrets of 32 characters or more, random ones: the output of
	// "openssl rand -hex 32", from the environment and not from the source. The
	// first one encrypts and all of them decrypt, so a new key goes first and
	// the old one stays until its sessions expire. Empty ones are passed over;
	// without any, the server makes one up, which is fine on a developer's
	// computer: everyone is signed out when it restarts.
	Keys []string
	// MaxAge is how long a session lasts after Set. Default 30 days. To make it
	// last while it is used, call Set again now and then.
	MaxAge time.Duration

	once  sync.Once
	aeads []cipher.AEAD
	err   error
}

// sealed is what the cookie has.
type sealed[T any] struct {
	Until int64 `json:"u"` // Unix time
	Value T     `json:"v"`
}

func (s *Sessions[T]) name() string {
	if s.Name == "" {
		return "session"
	}
	return s.Name
}

func (s *Sessions[T]) maxAge() time.Duration {
	if s.MaxAge <= 0 {
		return 30 * 24 * time.Hour
	}
	return s.MaxAge
}

func (s *Sessions[T]) ciphers() ([]cipher.AEAD, error) {
	s.once.Do(func() {
		if err := wire.Check(reflect.TypeFor[T]()); err != nil {
			s.err = fmt.Errorf("web.Sessions: the session cannot be kept: %w", err)
			return
		}
		var keys []string
		for _, k := range s.Keys {
			switch {
			case k == "":
			case len(k) < 32:
				s.err = fmt.Errorf("web.Sessions: a key of %d characters is too short to be secret; make one of 32 or more with \"openssl rand -hex 32\"", len(k))
				return
			default:
				keys = append(keys, k)
			}
		}
		if k := devKey.Load(); len(keys) == 0 && k != nil {
			keys = []string{*k}
		}
		if len(keys) == 0 {
			slog.Warn("web.Sessions: there is no key in Keys, so the sessions of " + s.name() + " end when this program does; give it one made with \"openssl rand -hex 32\"")
			keys = []string{rand.Text() + rand.Text()}
		}
		for _, k := range keys {
			// The name binds the key to this cookie: a session of one Sessions
			// is not one of another with the same key.
			key, err := hkdf.Key(sha256.New, []byte(k), nil, "tela web session "+s.name(), 32)
			if err != nil {
				s.err = err
				return
			}
			block, err := aes.NewCipher(key)
			if err != nil {
				s.err = err
				return
			}
			a, err := cipher.NewGCMWithRandomNonce(block)
			if err != nil {
				s.err = err
				return
			}
			s.aeads = append(s.aeads, a)
		}
	})
	return s.aeads, s.err
}

// Get returns the session of the caller; false when there is none, it expired,
// or it is not one that this server made.
func (s *Sessions[T]) Get(ctx context.Context) (T, bool) {
	var zero T
	x := exchangeOf(ctx, "web.Sessions.Get")
	v, ok := x.cookie("__Host-" + s.name())
	if !ok && !x.secure {
		v, ok = x.cookie(s.name())
	}
	if !ok || v == "" {
		return zero, false
	}
	aeads, err := s.ciphers()
	if err != nil {
		slog.Error(err.Error())
		return zero, false
	}
	b, err := base64.RawURLEncoding.DecodeString(v)
	if err != nil {
		return zero, false
	}
	for _, a := range aeads {
		text, err := a.Open(nil, nil, b, nil)
		if err != nil {
			continue
		}
		var in sealed[T]
		if wire.Unmarshal(text, &in) != nil || time.Now().Unix() >= in.Until {
			return zero, false // another version of T, or old
		}
		return in.Value, true
	}
	return zero, false
}

// Set starts the caller's session, or changes it. A cookie has room for about 3
// KB: keep an ID in it, and the rest in the database.
func (s *Sessions[T]) Set(ctx context.Context, v T) error {
	x := exchangeOf(ctx, "web.Sessions.Set")
	aeads, err := s.ciphers()
	if err != nil {
		return err
	}
	age := s.maxAge()
	text, err := wire.Marshal(sealed[T]{time.Now().Add(age).Unix(), v})
	if err != nil {
		return fmt.Errorf("web.Sessions: the session cannot be kept: %w", err)
	}
	c := s.cookie(x)
	c.Value = base64.RawURLEncoding.EncodeToString(aeads[0].Seal(nil, nil, text, nil))
	c.MaxAge = int(age.Seconds())
	if len(c.Value) > 4000 { // browsers drop a cookie over 4096 bytes, name included
		return errors.New("web.Sessions: the session is too large for a cookie; keep an ID in it, and the rest on the server")
	}
	return SetCookie(ctx, c)
}

// SignedIn returns a context whose calls are those of a client that signed in
// with the session v, for a test of what only they may do:
//
//	ctx := sessions.SignedIn(t.Context(), User{ID: 1})
//	notes, err := ListNotes.Call(ctx, filter) // the handler's Get has User{ID: 1}
//
// The handlers run in this program, with their middleware ([Use]), and the
// context keeps the cookies that they set, so that a call that signs out does
// it for the calls after. A program that called [SetServer] sends its calls
// there, without the session. Signed in to two Sessions, give the context of
// one to the other.
//
// It is for tests and jobs: it panics for the context of a call, which has the
// session of its caller, and for a v that cannot be kept in a cookie.
func (s *Sessions[T]) SignedIn(ctx context.Context, v T) context.Context {
	if answering(ctx) {
		panic("web.Sessions.SignedIn: this is the context of a call, which has its caller's session; pass the context of a test (t.Context()) or context.Background()")
	}
	jar, _ := cookiejar.New(nil) // it never fails
	if before, ok := ctx.Value(jarKey{}).(http.CookieJar); ok {
		// A copy: the context that came in stays as it was.
		jar.SetCookies(localURL, before.Cookies(localURL))
	}
	ctx = context.WithValue(ctx, jarKey{}, http.CookieJar(jar))
	if err := s.Set(localRequest(ctx, "signed-in", jar), v); err != nil {
		panic("web.Sessions.SignedIn: " + err.Error())
	}
	return ctx
}

// Clear ends the caller's session: the browser forgets the cookie.
func (s *Sessions[T]) Clear(ctx context.Context) error {
	c := s.cookie(exchangeOf(ctx, "web.Sessions.Clear"))
	c.MaxAge = -1
	return SetCookie(ctx, c)
}

// cookieName is the name with a prefix that makes browsers refuse a cookie of
// this name from a subdomain or over http.
func (s *Sessions[T]) cookieName(x *exchange) string {
	if x.secure {
		return "__Host-" + s.name()
	}
	return s.name()
}

func (s *Sessions[T]) cookie(x *exchange) *http.Cookie {
	return &http.Cookie{Name: s.cookieName(x), Path: "/", HttpOnly: true, Secure: x.secure, SameSite: http.SameSiteLaxMode}
}
