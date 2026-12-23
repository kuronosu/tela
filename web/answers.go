package web

import (
	"context"
	"errors"
	"time"

	"github.com/kuronosu/tela/internal/webshell"
	"github.com/kuronosu/tela/internal/wire"
)

// What a page that a server made has besides the screen (ADR-355): the answers
// that the screen shows, so that the program that takes the page over shows
// them from its first frame and does not ask again.

// answer is one of them. The JSON is in a script element of the page.
type answer struct {
	Name   string `json:"n"`
	Req    raw    `json:"q"`
	Result raw    `json:"r,omitempty"`
	Err    *Error `json:"e,omitempty"`
}

func answerKey(name string, req []byte) string { return name + "?" + string(req) }

// pageFresh is how long after the start of the program the answers of its page
// count as up to date, whatever the StaleTime.
const pageFresh = time.Minute

// readAnswers returns the answers of a page by request.
func readAnswers(data []byte) map[string]answer {
	if len(data) == 0 {
		return nil
	}
	var list []answer
	if err := wire.Unmarshal(data, &list); err != nil {
		logError("web: the data of the page cannot be read: " + err.Error()) // another version's
		return nil
	}
	m := make(map[string]answer, len(list))
	for _, a := range list {
		for _, r := range []*raw{&a.Req, &a.Result} {
			if *r == nil {
				*r = raw("null") // a nil slice, which the decoder leaves out
			}
		}
		m[answerKey(a.Name, a.Req)] = a
	}
	return m
}

// ahead gives a new entry the answer that the page has.
func (e *entry) ahead(ctx context.Context) {
	a, ok := answerOf(ctx, e)
	if !ok && len(e.c.page) > 0 {
		// The page has the request with the escapes of a script element.
		a, ok = e.c.page[answerKey(e.d.name, webshell.Escape(nil, e.body))]
	}
	if !ok {
		return
	}
	if a.Err != nil {
		e.err = a.Err
	} else {
		v, err := e.decode(a.Result)
		if err != nil {
			return // another version's: ask
		}
		e.server, e.shown, e.has = v, v, true
	}
	e.at, e.given = e.c.born, !e.c.old
}

// settled reports whether err is an answer: to ask again would bring it again.
func settled(err error) (*Error, bool) {
	var e *Error
	if !errors.As(err, &e) {
		return nil, false
	}
	switch e.Code {
	case Internal, Unavailable, TimedOut, TooMany, Unimplemented:
		return nil, false
	}
	return e, true
}
