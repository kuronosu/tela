package oauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// DPoP (RFC 9449): the server binds the tokens to a public key, and each
// request that uses them carries a proof signed with the private one, a JWT
// that names the request.

// dpopKey is the key the tokens of one sign-in are bound to. It does not
// change once made.
type dpopKey struct {
	priv *ecdsa.PrivateKey
	x, y string // of its JWK
}

func newDPoPKey() (*dpopKey, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("oauth: making the DPoP key: %w", err)
	}
	return dpopKeyOf(priv)
}

// parseDPoPKey reads the key as it is stored.
func parseDPoPKey(b []byte) (*dpopKey, error) {
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), b)
	if err != nil {
		return nil, err
	}
	return dpopKeyOf(priv)
}

func dpopKeyOf(priv *ecdsa.PrivateKey) (*dpopKey, error) {
	p, err := priv.PublicKey.Bytes() // 4, x and y
	if err != nil {
		return nil, fmt.Errorf("oauth: the DPoP key: %w", err)
	}
	return &dpopKey{priv, b64(p[1:33]), b64(p[33:])}, nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// jwk returns the public key, its members in the order RFC 7638 hashes them.
func (k *dpopKey) jwk() string {
	return `{"crv":"P-256","kty":"EC","x":"` + k.x + `","y":"` + k.y + `"}`
}

// thumbprint names the key in an authorization request (RFC 9449 §10).
func (k *dpopKey) thumbprint() string {
	sum := sha256.Sum256([]byte(k.jwk()))
	return b64(sum[:])
}

// proof returns the JWT for one request (RFC 9449 §4.2). nonce is the
// server's, and accessToken the one the request presents; both may be empty.
func (k *dpopKey) proof(method, uri, nonce, accessToken string) (string, error) {
	if method == "" {
		method = http.MethodGet
	}
	claims := map[string]any{"jti": randomString(16), "htm": method, "htu": uri, "iat": now().Unix()}
	if nonce != "" {
		claims["nonce"] = nonce
	}
	if accessToken != "" {
		sum := sha256.Sum256([]byte(accessToken))
		claims["ath"] = b64(sum[:])
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signed := b64([]byte(`{"typ":"dpop+jwt","alg":"ES256","jwk":`+k.jwk()+`}`)) + "." + b64(body)
	sum := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, k.priv, sum[:])
	if err != nil {
		return "", fmt.Errorf("oauth: signing the DPoP proof: %w", err)
	}
	sig := make([]byte, 64) // JWS wants r and s, not DER
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signed + "." + b64(sig), nil
}

// targetURI is the URI a proof names: without query and fragment.
func targetURI(u *url.URL, host string) string {
	t := url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path, RawPath: u.RawPath}
	if host != "" {
		t.Host = host
	}
	if t.Path == "" {
		t.Path = "/"
	}
	return t.String()
}

// newKey returns the key for new tokens, nil without Config.DPoP.
func (s *Session) newKey(ctx context.Context) (*dpopKey, error) {
	if !s.cfg.DPoP {
		return nil, nil
	}
	if s.cfg.Issuer != "" {
		// Without metadata, or with none about DPoP, the server is asked anyway.
		if m, err := s.published(ctx); err == nil && len(m.DPoPAlgs) > 0 && !slices.Contains(m.DPoPAlgs, "ES256") {
			return nil, fmt.Errorf("oauth: Config.DPoP signs with ES256, and the issuer %s accepts only %s; leave DPoP off for this server", m.Issuer, strings.Join(m.DPoPAlgs, ", "))
		}
	}
	return newDPoPKey()
}

// prove adds to r its proof, with the nonce of an answer that asked for one, or
// "" for the last that the server of r gave. It returns the one it used.
func (s *Session) prove(r *http.Request, k *dpopKey, nonce, accessToken string) (used string, err error) {
	if nonce == "" {
		nonce = s.nonce(r.URL)
	}
	p, err := k.proof(r.Method, targetURI(r.URL, r.Host), nonce, accessToken)
	if err != nil {
		return "", err
	}
	r.Header.Set("DPoP", p)
	return nonce, nil
}

// nonce returns the last DPoP-Nonce of the server of u. Each server has its
// own (RFC 9449 §9).
func (s *Session) nonce(u *url.URL) string {
	s.nonceMu.Lock()
	defer s.nonceMu.Unlock()
	return s.nonces[u.Scheme+"://"+u.Host]
}

// noteNonce keeps the DPoP-Nonce of an answer of the server of u, for the next
// proofs (RFC 9449 §8.2).
func (s *Session) noteNonce(u *url.URL, h http.Header) {
	n := h.Get("DPoP-Nonce")
	if n == "" {
		return
	}
	s.nonceMu.Lock()
	defer s.nonceMu.Unlock()
	if s.nonces == nil {
		s.nonces = map[string]string{}
	}
	s.nonces[u.Scheme+"://"+u.Host] = n
}

// nonceAsked reports whether an API refused a request for its proof's nonce,
// which says nothing about the token.
func nonceAsked(resp *http.Response) bool {
	return resp.StatusCode == http.StatusUnauthorized && slices.ContainsFunc(resp.Header.Values("WWW-Authenticate"), func(v string) bool {
		return strings.Contains(v, "use_dpop_nonce")
	})
}

// discard closes an answer that another replaces. Reading what is left of a
// short one keeps the connection.
func discard(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	resp.Body.Close()
}
