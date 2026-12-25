//go:build !js

package web

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"strings"
)

// The token of the forms that a browser sends by itself (SubmitTo, ADR-420), a
// second protection beside the origin of the request: the form has a random value
// that the browser has in a cookie too, and a page of another site can neither
// read nor set that cookie. Nothing is kept on the server, so that every copy of
// it takes the forms of the others.

const (
	// formCookie is the name of the cookie, "__Host-" before it over https: then a
	// subdomain cannot set it, nor who changes what goes over http.
	formCookie     = "tela-form"
	formSecretSize = 16
)

// maybeHTTP reports whether the browser of r may be one that takes no cookie
// that is only for https: on http://localhost (secure), or on http in a network,
// which it does not tell but by the Sec-Fetch-Site that it leaves out.
func (h *handler) maybeHTTP(r *http.Request) bool {
	if r.TLS != nil || h.forwardedProto(r) == "https" || strings.HasPrefix(r.Header.Get("Origin"), "https:") {
		return false
	}
	return !secure(r) || r.Header.Get("Sec-Fetch-Site") == ""
}

// formSecret returns the value of the cookie, nil without one to believe.
func (h *handler) formSecret(r *http.Request) []byte {
	names := []string{"__Host-" + formCookie, formCookie}
	if !h.maybeHTTP(r) {
		names = names[:1]
	}
	for _, name := range names {
		if c, err := r.Cookie(name); err == nil {
			if b, err := base64.RawURLEncoding.DecodeString(c.Value); err == nil && len(b) == formSecretSize {
				return b
			}
		}
	}
	return nil
}

// newFormSecret makes the value and sends it, under both names to a browser that
// may drop the first. The browser forgets it when it is closed. Not
// SameSite=Strict: who came by a link of another site would seem to have none,
// and a new one would break the forms of the other tabs.
func (h *handler) newFormSecret(w http.ResponseWriter, r *http.Request) []byte {
	b := make([]byte, formSecretSize)
	_, _ = rand.Read(b) // it never fails
	c := http.Cookie{Name: "__Host-" + formCookie, Value: base64.RawURLEncoding.EncodeToString(b), Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
	http.SetCookie(w, &c)
	if h.maybeHTTP(r) {
		c.Name, c.Secure = formCookie, false
		http.SetCookie(w, &c)
	}
	return b
}

// formToken returns the secret as a page has it, another text each time: from the
// lengths of compressed pages one could learn a text that stays (BREACH).
func formToken(secret []byte) string {
	n := len(secret)
	b := make([]byte, 2*n)
	_, _ = rand.Read(b[:n])
	subtle.XORBytes(b[n:], b[:n], secret)
	return base64.RawURLEncoding.EncodeToString(b)
}

// isTokenOf reports whether token was made from secret, nil for none.
func isTokenOf(token string, secret []byte) bool {
	n := len(secret)
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || n == 0 || len(b) != 2*n {
		return false
	}
	subtle.XORBytes(b[n:], b[n:], b[:n])
	return subtle.ConstantTimeCompare(b[n:], secret) == 1
}
