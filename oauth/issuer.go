package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// What a server publishes about itself (RFC 8414, OpenID Connect Discovery):
// the endpoints that a Config with an Issuer leaves empty, and what the check
// of RFC 9207 needs. An authorization response names the server that made it,
// in "iss", so that a response of one server is not taken for that of another
// (the mix-up attack, RFC 9700 §4.4). For a Config without an Issuer it is
// learned from the metadata of the server of AuthURL, and without such a
// document nothing is checked.

// serverMetadata is the part of an authorization server's metadata that is
// used.
type serverMetadata struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	DeviceEndpoint        string `json:"device_authorization_endpoint"`
	RevocationEndpoint    string `json:"revocation_endpoint"`
	// ResponsesHaveIssuer says that every authorization response has "iss"
	// (RFC 9207 §3).
	ResponsesHaveIssuer bool `json:"authorization_response_iss_parameter_supported"`
	// DPoPAlgs are the algorithms of the proofs it takes (RFC 9449 §5.1).
	DPoPAlgs []string `json:"dpop_signing_alg_values_supported"`
}

// Where RFC 8414 and OpenID Connect Discovery put the metadata: the first
// before the path of the issuer and the second after it.
const (
	wellKnownOAuth  = "/.well-known/oauth-authorization-server"
	wellKnownOpenID = "/.well-known/openid-configuration"
)

// metadata returns the metadata that the redirect is judged by, nil for none:
// of the Issuer, or of the server of AuthURL when it publishes one at its
// origin. The latter counts only if it is the one of that origin's issuer (RFC
// 8414 §3.3) and of this authorization endpoint, so that an issuer with a path,
// which would publish it elsewhere, is not judged by another's.
func (s *Session) metadata(ctx context.Context) *serverMetadata {
	if s.cfg.Issuer != "" {
		m, err := s.published(ctx)
		if err != nil {
			return &serverMetadata{Issuer: s.cfg.Issuer}
		}
		return m
	}
	auth, err := url.Parse(s.cfg.AuthURL)
	if err != nil {
		return nil
	}
	origin := auth.Scheme + "://" + auth.Host
	for _, path := range []string{wellKnownOAuth, wellKnownOpenID} {
		m, err := s.fetchMetadata(ctx, origin+path)
		if err == nil && (m.Issuer == origin || m.Issuer == origin+"/") && sameEndpoint(m.AuthorizationEndpoint, auth) {
			return m
		}
	}
	return nil
}

// fetchMetadata reads the document at address. The error is an errUnpublished
// when the server has none there, or something else.
func (s *Session) fetchMetadata(ctx context.Context, address string) (*serverMetadata, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.cfg.client().Do(req)
	if err != nil {
		return nil, unwrapURL(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return nil, errUnpublished(fmt.Sprintf("HTTP %d", resp.StatusCode))
	default: // such as a 429: it does not say what the server has
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, err
	}
	var m serverMetadata
	if json.Unmarshal(b, &m) != nil {
		return nil, errUnpublished("it is not the JSON of a server's metadata")
	}
	return &m, nil
}

// errUnpublished is why what a server answers is not its metadata: to ask again
// would not help.
type errUnpublished string

func (e errUnpublished) Error() string { return string(e) }

// issuerDoc is the metadata of an issuer, or why it could not be read, for all
// who asked while it was being read.
type issuerDoc struct {
	done chan struct{} // closed once the others are there
	m    *serverMetadata
	err  error
}

// issuerKey names an issuer and who asks it: an app may give a client that
// reaches another server.
type issuerKey struct {
	issuer string
	client *http.Client
}

// issuerDocs has what is being read, and what could be read, which is kept
// while the program runs.
var issuerDocs = struct {
	sync.Mutex
	m map[issuerKey]*issuerDoc
}{m: map[issuerKey]*issuerDoc{}}

// published returns the metadata of Config.Issuer, in which every endpoint is
// valid. It waits for metadataTimeout at most, and no longer than ctx.
func (s *Session) published(ctx context.Context) (*serverMetadata, error) {
	key := issuerKey{s.cfg.Issuer, s.cfg.client()}
	issuerDocs.Lock()
	d := issuerDocs.m[key]
	if d == nil {
		d = &issuerDoc{done: make(chan struct{})}
		issuerDocs.m[key] = d
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), metadataTimeout)
			defer cancel()
			d.m, d.err = s.readPublished(ctx)
			if d.err != nil { // the next one asks again
				issuerDocs.Lock()
				delete(issuerDocs.m, key)
				issuerDocs.Unlock()
			}
			close(d.done)
		}()
	}
	issuerDocs.Unlock()
	select {
	case <-d.done:
		return d.m, d.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// readPublished asks the issuer for its metadata.
func (s *Session) readPublished(ctx context.Context) (*serverMetadata, error) {
	u, err := url.Parse(s.cfg.Issuer)
	if err != nil {
		return nil, err
	}
	origin, path := u.Scheme+"://"+u.Host, strings.TrimSuffix(u.EscapedPath(), "/")
	var tried []string
	unpublished := true
	for _, address := range []string{origin + wellKnownOAuth + path, origin + path + wellKnownOpenID} {
		m, err := s.fetchMetadata(ctx, address)
		if err == nil {
			err = m.check(s.cfg.Issuer)
		}
		if err == nil {
			return m, nil
		}
		if _, ok := errors.AsType[errUnpublished](err); !ok {
			unpublished = false
		}
		tried = append(tried, address+": "+err.Error())
	}
	why := "no metadata of the issuer " + s.cfg.Issuer + " (" + strings.Join(tried, "; ") + ")"
	if unpublished {
		return nil, errUnpublished(why)
	}
	return nil, errors.New(why)
}

// check reports what is wrong with the metadata of issuer.
func (m *serverMetadata) check(issuer string) error {
	if m.Issuer != issuer {
		return errUnpublished(fmt.Sprintf("it is of the issuer %q", m.Issuer))
	}
	for _, e := range []string{m.AuthorizationEndpoint, m.TokenEndpoint, m.DeviceEndpoint, m.RevocationEndpoint} {
		if e == "" {
			continue
		}
		if err := checkEndpoint(e); err != nil {
			return errUnpublished(err.Error())
		}
	}
	return nil
}

// endpoint names one of the Config's: its field, and what the metadata calls it.
type endpoint struct {
	field, name string
	own         func(*Config) string
	published   func(*serverMetadata) string
}

var (
	authEndpoint = endpoint{"AuthURL", "authorization_endpoint",
		func(c *Config) string { return c.AuthURL }, func(m *serverMetadata) string { return m.AuthorizationEndpoint }}
	tokenEndpoint = endpoint{"TokenURL", "token_endpoint",
		func(c *Config) string { return c.TokenURL }, func(m *serverMetadata) string { return m.TokenEndpoint }}
	deviceEndpoint = endpoint{"DeviceURL", "device_authorization_endpoint",
		func(c *Config) string { return c.DeviceURL }, func(m *serverMetadata) string { return m.DeviceEndpoint }}
)

// endpoint returns the URL of e, of the Config or else of what the Issuer
// publishes, or an error that says what flow is missing.
func (s *Session) endpoint(ctx context.Context, flow string, e endpoint) (string, error) {
	if u := e.own(&s.cfg); u != "" {
		return u, nil
	}
	if s.cfg.Issuer == "" {
		return "", fmt.Errorf("oauth: %s needs Config.%s; set it to the server's endpoint (https://…), or set Config.Issuer for a server that publishes its endpoints", flow, e.field)
	}
	m, err := s.published(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("oauth: %s needs Config.%s, and there is %w; write the Issuer as the server does, letter by letter, or set %s to the server's endpoint (https://…)", flow, e.field, err, e.field)
	}
	u := e.published(m)
	if u == "" {
		return "", fmt.Errorf("oauth: %s needs Config.%s, and the issuer %s publishes no %s; set %s if the server has one", flow, e.field, m.Issuer, e.name, e.field)
	}
	return u, nil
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
		return fmt.Errorf("oauth: the redirect comes from the issuer %q, not from %q, the one of the Config's server (RFC 9207)", q.Get("iss"), m.Issuer)
	case !q.Has("iss") && m.ResponsesHaveIssuer:
		return fmt.Errorf("oauth: the redirect does not name its issuer, as %q says its redirects do (RFC 9207)", m.Issuer)
	}
	return nil
}
