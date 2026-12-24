//go:build !js

package web_test

import (
	"context"
	"iter"
	"strings"
	"testing"

	"github.com/kuronosu/tela/web"
)

var (
	declaredOne    = web.Query[int, string]("declaredtest.one")
	declaredOther  = web.Query[int, string]("declaredtest.other")
	declaredChange = web.Mutation[int, string]("declaredtest.change")
	declaredStream = web.Stream[int, string]("declaredtest.stream")
	declaredSocket = web.Socket[int, int, string]("declaredtest.socket")
)

// A declared function is a func, and goes through what takes one and back.
func TestDeclaredIsFunc(t *testing.T) {
	var plain func(context.Context, int) (string, error) = declaredOne
	for f, want := range map[interface{ Name() string }]string{
		&declaredOne: "one", &declaredOther: "other", &declaredChange: "change", &declaredStream: "stream", &declaredSocket: "socket",
	} {
		if got := f.Name(); got != "declaredtest."+want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	if got := web.QueryFunc[int, string](plain).Name(); got != "declaredtest.one" {
		t.Error(got)
	}
}

// Go takes any func of the same signature for a declared one: it is refused,
// and it is not called.
func TestNotDeclared(t *testing.T) {
	ran := false
	plain := func(context.Context, int) (string, error) { ran = true; return "", nil }
	stream := func(context.Context, int, ...web.StreamOption) iter.Seq2[string, error] { ran = true; return nil }
	socket := func(context.Context, int, func(context.Context, *web.Conn[int, string]) error, ...web.StreamOption) error {
		ran = true
		return nil
	}
	wrapped := func(ctx context.Context, n int) (string, error) { return declaredOne(ctx, n) }
	for want, f := range map[string]func(){
		"not declared with web.Query":    func() { web.QueryFunc[int, string](plain).Handle(plain) },
		"declared with web.Query:":       func() { web.QueryFunc[int, string](wrapped).Name() },
		"not declared with web.Mutation": func() { web.MutationFunc[int, string](plain).Name() },
		"declared with web.Mutation:":    func() { web.MutationFunc[int, string](declaredOne).Name() },
		"not declared with web.Stream":   func() { web.StreamFunc[int, string](stream).Name() },
		"not declared with web.Socket":   func() { web.SocketFunc[int, int, string](socket).Name() },
		"a nil function":                 func() { web.QueryFunc[int, string](nil).Invalidate() },
		"declared with web.Socket":       func() { web.SocketFunc[int, int, string](nil).Name() },
	} {
		if msg := panics(f); !strings.Contains(msg, want) {
			t.Errorf("%q does not say %q", msg, want)
		}
	}
	if ran {
		t.Error("a func that is not declared was called")
	}
}
