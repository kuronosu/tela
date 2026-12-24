package web

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// SubmitTo makes an h.Form send its fields to a function that changes
// something, with the program of the app or without it (ADR-364):
//
//	type Joining struct {
//	    Email string `json:"email"`
//	    Age   int    `json:"age"`
//	}
//
//	var Join = web.Mutation[Joining, web.None]("join")
//
//	func JoinPage() tela.Node {
//	    join := web.UseMutation(Join)
//	    if join.IsSuccess {
//	        return router.Navigate{To: "/thanks"}
//	    }
//	    return Form(web.SubmitTo(join),
//	        Label(Text("Email "), Input(Name("email"), Type("email"))),
//	        Label(Text("Age "), Input(Name("age"), Type("number"))),
//	        If(join.Err != nil, P(Text(fmt.Sprint(join.Err)))),
//	        Button(Disabled(join.IsPending), Text("Join")))
//	}
//
// The request is a struct of strings, numbers and bools, or [None], and it
// panics for another. A field goes where its h.Name says, which is the name in
// the JSON, in letters of any case. A text that is no number for a number ends
// in an [Invalid] error with the name in Error.Fields, before the handler. An
// empty one is 0, which is also what a browser sends by itself for a field of
// h.Type("number") with another text. For a bool, "true", "on" and "1" are true.
// Whether the values make sense is for the handler to say: it gets what anyone
// sent.
//
// In a running program it calls Mutate, and nothing while another call is
// pending. When it worked, the fields with a DefaultValue, or without any value,
// have that again. An OnSubmit on the form runs first, and its PreventDefault
// ends it there.
//
// A page that a server made ([Pages]) has a form that the browser sends by
// itself, so that a page with nothing else to do needs no program: leave the
// fields to it (DefaultValue, not Bind), and have no handler in the page. The
// server calls the function as any other, with its middleware, its limits and
// its sessions, and builds the screen again with what [UseMutation] has then:
//
//   - After an error it is the answer, with the status of the error's [Code] and
//     what the visitor typed in the fields, but for passwords, read-only fields
//     and those that are not displayed.
//   - When it worked the browser is sent to where the router.Navigate of the
//     screen says, or to the same page again, which has what changed and no more
//     of the result: say thanks in another screen. To load it again sends
//     nothing twice.
//
// Such a form comes from a page of this server only, or of one in
// [TrustOrigins], as every call.
func SubmitTo[Req, Resp any](to MutationResult[Req, Resp]) tela.Prop {
	m := to.m
	if m == nil {
		panic("web: SubmitTo was given a zero MutationResult; use the one web.UseMutation returned")
	}
	d := m.f.d
	form, err := wire.FormOf(d.req)
	if err != nil {
		panic(fmt.Sprintf("web.SubmitTo(%s): %v; send another request with Mutate, in an OnSubmit", d.name, err))
	}
	return core.SubmitTo(&core.FormAction{
		Key:   formKey(d.name, m.at),
		Takes: form.Has,
		Submit: func(fields []core.FormField, reset func()) {
			if to.IsPending {
				return
			}
			var req Req
			body, err := formRequest(form, fields)
			if err == nil {
				err = d.decodeRequest(body, &req)
			}
			if err != nil {
				m.run++
				m.set.Update(func(s mutationState[Resp]) mutationState[Resp] {
					s.err, s.pending, s.done = err, false, false
					return s
				})
				return
			}
			to.Mutate(req, func(_ Resp, err error) {
				if err == nil {
					reset()
				}
			})
		},
	})
}

// formRequest returns the encoded request of a form.
func formRequest(form *wire.Form, fields []core.FormField) ([]byte, error) {
	body, wrong := form.Encode(func(yield func(name, text string) bool) {
		for _, f := range fields {
			if !yield(f.Name, f.Value) {
				return
			}
		}
	})
	if wrong != nil {
		var all []string
		for _, name := range slices.Sorted(maps.Keys(wrong)) {
			all = append(all, name+" "+wrong[name])
		}
		return nil, &Error{Code: Invalid, Message: strings.Join(all, ", "), Fields: wrong}
	}
	return body, nil
}

// formKey names a form in a page: the function, and which UseMutation of it.
func formKey(name string, at int) string { return name + ":" + strconv.Itoa(at) }

// placeInPage counts the UseMutation calls for a function in a page that is
// being made: one that is made again to answer a form has them in the same
// order.
func placeInPage(o core.Owner, name string) int {
	if _, ok := o.Markup(); !ok {
		return 0
	}
	n := core.TreeLocal(&placesKey, func() map[string]int { return map[string]int{} })
	n[name]++
	return n[name] - 1
}

var placesKey byte

// sentForm is a form that the browser sent, and what the function answered: err,
// or out.
type sentForm struct {
	core.SentForm
	out []byte
	err error
	// taken says that a UseMutation has it.
	taken bool
}

type sentKey struct{}

// sentTo returns the form that the page of ctx answers when it is one of m, nil
// for none.
func (m *mutation[Req, Resp]) sentTo(ctx context.Context) *sentForm {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(sentKey{}).(*sentForm)
	if s == nil || s.Key != formKey(m.f.d.name, m.at) {
		return nil
	}
	s.taken = true
	return s
}
