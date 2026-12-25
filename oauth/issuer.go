package oauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// The check of RFC 9207: an authorization response names the server that
// made it, in "iss", so that a response of one server is not taken for that
// of another (the mix-up attack, RFC 9700 §4.4). The app configures
// endpoints and no issuer, so the issuer is learned from the metadata the
// server of AuthURL publishes about itself (RFC 8414). Without such a
// document nothing is checked.

// serverMetadata is the part of an authorization server's metadata that the
// check needs.
type serverMetadata struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	// ResponsesHaveIssuer says that every authorization response has "iss"
	// (RFC 9207 §3).
	ResponsesHaveIssuer bool `json:"authorization_response_iss_parameter_supported"`
}

// wellKnown are where RFC 8414 and OpenID Connect Discovery put the metadata
// of an issuer that has no path.
var wellKnown = []string{"/.well-known/oauth-authorization-server", "/.well-known/openid-configuration"}

// metadata returns the metadata of the server of Config.AuthURL, nil when it
// publishes none at its origin. A document counts only if it is the one of
// that origin's issuer (RFC 8414 §3.3) and of this authorization endpoint,
// so that an issuer with a path, which would publish it elsewhere, is not
// judged by another's.
func (s *Session) metadata(ctx context.Context) *serverMetadata {
	auth, err := url.Parse(s.cfg.AuthURL)
	if err != nil {
		return nil
	}
	origin := auth.Scheme + "://" + auth.Host
	for _, path := range wellKnown {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
		if err != nil {
			return nil
		}
		req.Header.Set("Accept", "application/json")
		resp, err := s.cfg.client().Do(req)
		if err != nil {
			continue
		}
		var m serverMetadata
		err = json.NewDecoder(io.LimitReader(resp.Body, maxResponse)).Decode(&m)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		if (m.Issuer == origin || m.Issuer == origin+"/") && sameEndpoint(m.AuthorizationEndpoint, auth) {
			return &m
		}
	}
	return nil
}

// sameEndpoint reports whether endpoint is auth, whose query, if the Config
// has one, is not part of it.
func sameEndpoint(endpoint string, auth *url.URL) bool {
	u, err := url.Parse(endpoint)
	return err == nil && u.Scheme == auth.Scheme && u.Host == auth.Host && u.EscapedPath() == auth.EscapedPath()
}

// checkIssuer judges the "iss" of an authorization response, q, of a server
// whose metadata is m (RFC 9207 §2.4).
func checkIssuer(m *serverMetadata, q url.Values) error {
	if m == nil {
		return nil
	}
	switch {
	case q.Has("iss") && q.Get("iss") != m.Issuer:
		return fmt.Errorf("oauth: the redirect comes from the issuer %q, not from %q, the one of Config.AuthURL (RFC 9207)", q.Get("iss"), m.Issuer)
	case !q.Has("iss") && m.ResponsesHaveIssuer:
		return fmt.Errorf("oauth: the redirect does not name its issuer, as %q says its redirects do (RFC 9207)", m.Issuer)
	}
	return nil
}
