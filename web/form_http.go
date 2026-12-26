//go:build !js

package web

import (
	"bufio"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/kuronosu/tela/internal/core"
)

// isForm reports whether r is what a browser sends for a form, with files or
// without.
func isForm(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return r.Method == "POST" && err == nil && (t == "application/x-www-form-urlencoded" || t == filesType) && r.Header.Get("Content-Encoding") == ""
}

// serveForm answers a form of a page that the browser sent by itself, to the
// address of the page (SubmitTo): it calls the function as serveFunc does, and
// makes the page again with the answer, or sends the browser on.
func (h *handler) serveForm(w *clientWriter, r *http.Request, name string) {
	w.Header().Set("Cache-Control", "no-store")
	// What a form sends has a type that a page of any other site can send too, so
	// that here the browser has to say where the form is from: all of them do
	// since 2020.
	if r.Header.Get("Sec-Fetch-Site") == "" && r.Header.Get("Origin") == "" || h.cross.Check(r) != nil {
		refuse(w, Errorf(Forbidden, "This form was not sent from a page of this server."))
		return
	}
	d, sent, e := h.readForm(w, r)
	if sent != nil {
		defer sent.removeFiles()
	}
	if d == nil {
		refuse(w, e)
		return
	}
	_, run, none := h.find(d.name)
	if none != nil {
		refuse(w, none)
		return
	}

	if e == nil && !isTokenOf(sent.token, h.formSecret(r)) {
		e = Errorf(Forbidden, "This was not sent: the page was too old, or the browser keeps no cookies. Send it again.")
	}

	x := newPageExchange(r)
	if e == nil {
		out, err := h.callForm(r, x, d, run, sent.Fields)
		if err != nil && !errors.As(err, &e) {
			return // the client left
		}
		sent.out = out
	}
	p, sh := h.pages, h.site.shell()
	at := p.address(r, name)
	lang, _ := language(r)
	if e != nil {
		sent.err = e
	} else {
		p.kept.drop(h.pageKey(r, sh, at, lang)) // it may show what the form changed
	}
	m := p.make(r, h, sh, at, lang, x, sent)
	if m == nil {
		return // the client left
	}
	x.mu.Lock()
	cookies := x.set
	x.mu.Unlock()
	switch {
	case m.location != "":
		m.status = http.StatusSeeOther // 302 is a GET by custom only, and 307 sends the form there
	case e == nil:
		m = &madePage{status: http.StatusSeeOther, location: p.location(at), personal: "a form", cookies: cookies}
	case !sent.taken || m.personal == withoutScreen:
		// The screen is another one by now, or none, and does not say it.
		for _, c := range cookies {
			http.SetCookie(w, c)
		}
		refuse(w, e)
		return
	case m.status == http.StatusOK:
		m.status = e.Code.status()
	}
	m.serve(w, r, h)
}

// callForm calls a function with the fields of a form, inside its middleware
// and its limits.
func (h *handler) callForm(r *http.Request, x *exchange, d *decl, run runner, fields []core.FormField) ([]byte, error) {
	form, err := d.formOf()
	if err != nil {
		return nil, Errorf(Invalid, "%s does not take a form", d.name)
	}
	body, files, err := formRequest(form, fields)
	if err != nil {
		// As a JSON that cannot be read: who may not call does not learn of it.
		run = d.within(func(context.Context, []byte, link) ([]byte, error) { return nil, err })
	} else if int64(len(body)) > d.maxRequest {
		return nil, d.tooLarge()
	}
	return d.invoke(withExchange(r.Context(), x), run, body, link{files: files})
}

// refuse answers a form without a page.
func refuse(w http.ResponseWriter, e *Error) {
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	http.Error(w, e.Error(), e.Code.status())
}

// maxFields is how many fields a form has at most, as in package multipart: each
// takes many times the memory of its bytes.
const maxFields = 1000

func tooMany() *Error {
	return Errorf(TooLarge, "The form has more than %d fields.", maxFields)
}

// readForm reads a form and finds the mutation that it is for, nil without one.
// The error is for the page when there is one, else for refuse.
func (h *handler) readForm(w *clientWriter, r *http.Request) (d *decl, sent *sentForm, _ *Error) {
	if t, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); t == filesType {
		return h.readFiles(w, r, params["boundary"])
	}
	// The first field, which the page wrote (webhtml), is a short one and names
	// the function, whose limit is that of the rest.
	in := bufio.NewReaderSize(r.Body, 512)
	first, _ := in.ReadSlice('&')
	key, ok := strings.CutPrefix(strings.TrimSuffix(string(first), "&"), core.FormKey+"=")
	key, err := url.QueryUnescape(key)
	if !ok || err != nil {
		key = ""
	}
	d, sent, e := formNamed(key)
	if e != nil {
		return nil, nil, e
	}
	var b []byte
	if r.ContentLength <= d.maxRequest+int64(len(first)) {
		b, err = io.ReadAll(http.MaxBytesReader(w.ResponseWriter, body{in, r.Body}, d.maxRequest))
	} else {
		err = &http.MaxBytesError{Limit: d.maxRequest}
	}
	if err != nil {
		w.Header().Set("Connection", "close") // and does not wait for the rest
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return d, sent, d.tooLarge()
		}
		return nil, nil, Errorf(Invalid, "The form did not arrive whole.")
	}
	for pair := range strings.SplitSeq(string(b), "&") {
		name, value, _ := strings.Cut(pair, "=")
		name, err := url.QueryUnescape(name)
		value, err2 := url.QueryUnescape(value)
		if err != nil || err2 != nil {
			return nil, nil, Errorf(Invalid, "The form cannot be read.")
		}
		if name == "" {
			continue
		}
		if len(sent.Fields) == maxFields {
			return d, sent, tooMany()
		}
		sent.add(name, value)
	}
	return d, sent, nil
}

// formNamed returns the mutation that a form is for, and the form without its
// fields, from what the page wrote in its field core.FormKey.
func formNamed(key string) (*decl, *sentForm, *Error) {
	parts := strings.Split(key, ":")
	if len(parts) < 3 || len(parts) > 4 {
		return nil, nil, Errorf(Invalid, "This is not a form of a page of this server.")
	}
	at, err := strconv.Atoi(parts[2])
	d := lookup(parts[0])
	if d == nil || d.kind != kindMutation || err != nil {
		return nil, nil, Errorf(Unimplemented, "This server does not take this form; the page may be of another version of it.")
	}
	sent := &sentForm{SentForm: core.SentForm{Key: parts[0] + ":" + parts[1], At: at}}
	if len(parts) == 4 {
		sent.token = parts[3]
	}
	return d, sent, nil
}

// add adds a field with a text.
func (s *sentForm) add(name, value string) {
	// HTML sends a line break as two characters, whatever the field had.
	s.Fields = append(s.Fields, core.FormField{Name: name, Value: strings.ReplaceAll(value, "\r\n", "\n")})
}

// body is the rest of a body that something reads through a buffer.
type body struct {
	io.Reader
	io.Closer
}
