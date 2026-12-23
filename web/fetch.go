package web

import (
	"context"
	"fmt"
	"io"
	"net/url"

	"github.com/kuronosu/tela/internal/core"
)

// RequestInit is what [Fetch] sends, with the names of the browser's.
type RequestInit struct {
	// Method is "GET" when empty.
	Method string
	// Headers of the request, such as "Content-Type" for the Body.
	Headers map[string]string
	// Body is sent as it is read on a desktop, and read whole first in a
	// browser.
	Body io.Reader
}

// Response is the answer to a [Fetch].
type Response struct {
	// Status is the HTTP status.
	Status int
	// Body is the content, which arrives as it is read. Close it.
	Body io.ReadCloser

	header func(string) string
}

// OK reports whether the status is a success (200 to 299).
func (r *Response) OK() bool { return r.Status >= 200 && r.Status < 300 }

// Header returns a header of the answer, "" when it has none. In a browser, one
// of another origin shows only what its server exposes.
func (r *Response) Header(name string) string {
	if r.header == nil {
		return ""
	}
	return r.header(name)
}

// Fetch makes an HTTP request, in a browser with its own fetch and on a desktop
// with net/http, which it keeps out of the browser's program. As in a browser,
// an answer of any status is no error, and a request that got none is an
// [Unavailable] one:
//
//	resp, err := web.Fetch(ctx, "/files/report.pdf")
//	if err != nil {
//	    return err
//	}
//	defer resp.Body.Close()
//
// A URL without a host is of the app's own server, under its base path: the one
// the page came from, or that of [SetServer]. It is for what is not a function:
// a file that is uploaded or downloaded, which an http.Handler beside [Handler]
// serves, and the API of another server. In a browser that server must allow it
// (CORS), and so must the page: see [CSP] and "connect-src".
//
// Like [QueryFunc.Call] it waits, so call it on a goroutine.
func Fetch(ctx context.Context, rawURL string, init ...RequestInit) (*Response, error) {
	r := request{method: "GET"}
	if len(init) > 1 {
		panic("web.Fetch takes one RequestInit at most")
	}
	if len(init) == 1 {
		if init[0].Method != "" {
			r.method = init[0].Method
		}
		r.headers, r.stream = init[0].Headers, init[0].Body
	}
	var err error
	if r.url, err = resolve(rawURL); err != nil {
		return nil, err
	}
	resp, err := transport(ctx, &r)
	if err != nil {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		return nil, unreached(ctx, err)
	}
	return &Response{Status: resp.status, Body: resp.body, header: resp.header}, nil
}

// resolve makes a URL of the app's server absolute.
func resolve(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("web.Fetch: %w", err)
	}
	if u.Host != "" || u.Scheme != "" {
		return rawURL, nil
	}
	base := ""
	if s := server.Load(); s != nil {
		base = s.base
	} else if InBrowser {
		if base, err = pageBase(); err != nil {
			return "", err
		}
	} else {
		hint := ""
		if core.DevNow() {
			hint = "; a program that has its own backend reads the file itself, or takes it from a function as []byte"
		}
		return "", Errorf(Unimplemented, "web.Fetch(%q): the URL has no host and no server is set with web.SetServer%s", rawURL, hint)
	}
	for len(rawURL) > 0 && rawURL[0] == '/' {
		rawURL = rawURL[1:]
	}
	return base + rawURL, nil
}
