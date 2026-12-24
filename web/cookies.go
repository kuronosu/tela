//go:build !js

package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/desktop"
)

// The cookies of a desktop client (ADR-363): those of the server of SetServer
// are kept in a file of the app's data folder, so that who signed in stays
// signed in, as in a browser.

// clients are the default clients of the servers, one for each origin, so that
// SetServer again finds the same cookies.
var clients = struct {
	sync.Mutex
	m map[clientKey]*http.Client
}{m: map[clientKey]*http.Client{}}

type clientKey struct {
	origin string
	memory bool
}

// defaultClient is the client of a server without HTTPClient.
func defaultClient(base string, memory bool) *http.Client {
	u, err := url.Parse(base)
	if err != nil {
		return otherClient // SetServer parsed it already
	}
	// A test must not write into the user's folders, nor be signed in by the
	// test before; TELA_DESKTOP_DIR, which telatest.TempDesktopDirs sets, is
	// how a test asks for the file.
	memory = memory || testing.Testing() && os.Getenv(desktop.DirEnv) == ""
	key := clientKey{originOf(u), memory}
	clients.Lock()
	defer clients.Unlock()
	c := clients.m[key]
	if c == nil {
		c = &http.Client{Jar: newCookieJar(u, memory)}
		clients.m[key] = c
	}
	return c
}

// originOf is the scheme, host and port of a URL, without a default port.
func originOf(u *url.URL) string {
	host := strings.ToLower(u.Host)
	switch u.Scheme {
	case "http":
		host = strings.TrimSuffix(host, ":80")
	case "https":
		host = strings.TrimSuffix(host, ":443")
	}
	return u.Scheme + "://" + host
}

// cookieJar holds the cookies of one origin and gives them to no other, which a
// jar of net/http does not promise: it knows neither ports nor, for a cookie
// without Secure, schemes. A redirect of the server elsewhere takes none.
type cookieJar struct {
	origin *url.URL
	inner  *cookiejar.Jar // does the matching of paths and expiry

	mu   sync.Mutex
	file string // "" keeps them in memory only
}

// keptCookie is a cookie in the file. Domain is empty for a host-only one.
type keptCookie struct {
	Name     string    `json:"name"`
	Value    string    `json:"value"`
	Quoted   bool      `json:"quoted,omitempty"`
	Domain   string    `json:"domain,omitempty"`
	Path     string    `json:"path"`
	Expires  time.Time `json:"expires"`
	Secure   bool      `json:"secure,omitempty"`
	HTTPOnly bool      `json:"httpOnly,omitempty"`
}

type cookieFile struct {
	Origin  string       `json:"origin"`
	Cookies []keptCookie `json:"cookies"`
}

func newCookieJar(server *url.URL, memory bool) *cookieJar {
	inner, _ := cookiejar.New(nil) // it never fails
	j := &cookieJar{origin: &url.URL{Scheme: server.Scheme, Host: server.Host, Path: "/"}, inner: inner}
	if memory {
		return j
	}
	dir, err := desktop.DataDir()
	if err != nil {
		logWarn("web: the cookies of the server are not kept: " + err.Error())
		return j
	}
	sum := sha256.Sum256([]byte(originOf(server)))
	j.file = filepath.Join(dir, "web-cookies-"+hex.EncodeToString(sum[:8])+".json")
	for _, k := range j.read() {
		j.inner.SetCookies(j.origin, []*http.Cookie{{Name: k.Name, Value: k.Value, Quoted: k.Quoted, Domain: k.Domain,
			Path: k.Path, Expires: k.Expires, Secure: k.Secure, HttpOnly: k.HTTPOnly}})
	}
	return j
}

func (j *cookieJar) Cookies(u *url.URL) []*http.Cookie {
	if originOf(u) != originOf(j.origin) {
		return nil
	}
	return j.inner.Cookies(u)
}

func (j *cookieJar) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if originOf(u) != originOf(j.origin) {
		return
	}
	j.inner.SetCookies(u, cookies)
	if len(cookies) > 0 {
		j.keep(u, cookies)
	}
}

// read returns the cookies of the file that have not expired. What it says of
// an error never has a value.
func (j *cookieJar) read() []keptCookie {
	data, err := os.ReadFile(j.file)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			logWarn("web: the cookies of the server cannot be read: " + err.Error())
		}
		return nil
	}
	var f cookieFile
	if json.Unmarshal(data, &f) != nil || f.Origin != originOf(j.origin) {
		logWarn("web: " + j.file + " is not a file of cookies of this server; it is replaced at the next one")
		return nil
	}
	return slices.DeleteFunc(f.Cookies, func(k keptCookie) bool { return !k.Expires.After(time.Now()) })
}

// keep applies what the server set to the file: a cookie with an expiry is
// written, and one that was deleted, or set again without an expiry, is taken
// out. A session cookie is for as long as the program runs, as in a browser:
// the server says it is not to outlive that. The file is read again first, so
// that what another run of the app signed out stays so.
func (j *cookieJar) keep(u *url.URL, cookies []*http.Cookie) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.file == "" {
		return
	}
	list, changed, now := j.read(), false, time.Now()
	for _, c := range cookies {
		k := keptCookie{Name: c.Name, Value: c.Value, Quoted: c.Quoted, Domain: strings.ToLower(strings.TrimPrefix(c.Domain, ".")),
			Path: c.Path, Secure: c.Secure, HTTPOnly: c.HttpOnly, Expires: c.Expires}
		if !strings.HasPrefix(k.Path, "/") {
			// RFC 6265 §5.1.4: the folder of the request.
			k.Path = u.Path[:max(strings.LastIndexByte(u.Path, '/'), 0)]
			if k.Path == "" {
				k.Path = "/"
			}
		}
		switch {
		case c.MaxAge > 0:
			k.Expires = now.Add(time.Duration(c.MaxAge) * time.Second)
		case c.MaxAge < 0:
			k.Expires = time.Time{}
		}
		at := slices.IndexFunc(list, func(o keptCookie) bool {
			return o.Name == k.Name && o.Path == k.Path && domainOf(o, j.origin) == domainOf(k, j.origin)
		})
		gone := !k.Expires.After(now)
		switch {
		case at >= 0 && gone:
			list = slices.Delete(list, at, at+1)
		case at >= 0:
			if list[at] == k {
				continue
			}
			list[at] = k
		case gone:
			continue
		default:
			list = append(list, k)
		}
		changed = true
	}
	if !changed {
		return
	}
	if err := j.write(list); err != nil {
		logWarn("web: the cookies of the server cannot be kept: " + err.Error())
	}
}

func domainOf(k keptCookie, origin *url.URL) string {
	if k.Domain == "" {
		return strings.ToLower(origin.Hostname())
	}
	return k.Domain
}

// write replaces the file, which only its user can read: CreateTemp makes it
// with mode 0600 (on Windows the folder's permissions protect it).
func (j *cookieJar) write(list []keptCookie) error {
	if len(list) == 0 {
		if err := os.Remove(j.file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(cookieFile{originOf(j.origin), list})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(j.file), ".web-cookies-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing once renamed
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), j.file)
}
