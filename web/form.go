package web

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// SubmitTo makes an h.Form send its fields to a function that changes
// something, with the program of the app or without it:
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
// The request is a struct of strings, bools, numbers, pointers to numbers and
// files ([File]), or [None], and it panics for another. A field goes where its
// h.Name says, which is the name in the JSON, in letters of any case. A text that
// is no number for a number ends in an [Invalid] error with the name in
// Error.Fields, before the handler. An empty one is 0, which is also what a browser
// sends by itself for a field of h.Type("number") with another text, or nil where
// the request has a pointer to a number (kit.NumberInput.BindOptional). For a bool,
// "true", "on" and "1" are true. Whether the values make sense is for the handler
// to say: it gets what anyone sent.
//
// A checkbox and a switch are a bool, and a group of radios and a select the key
// that is chosen, a string, a number or a bool:
//
//	kit.Checkbox{Name: "terms"}, // Terms bool `json:"terms"`
//	kit.RadioGroup[string]{Name: "plan", DefaultValue: new("free"), Items: plans}, // Plan string `json:"plan"`
//	kit.Select[int]{Name: "seats", Placeholder: "How many", Items: seats}, // Seats *int `json:"seats"`
//
// What is not checked or chosen is not sent, as in HTML: false, 0, "" or nil. A
// kit.FileInput is a [File], which tells of its limits; after an error the visitor
// chooses it again.
//
// In a running program it calls Mutate, and nothing while another call is
// pending. When it worked, the fields with a DefaultValue, or without any value,
// have that again. An OnSubmit on the form runs first, and its PreventDefault
// ends it there.
//
// A page that a server made ([Pages]) has a form that the browser sends by
// itself, so that a page with nothing else to do needs no program: leave the
// fields to it (DefaultValue and DefaultChecked, not Bind, Value or Checked), and
// have no handler in the page. The
// server calls the function as any other, with its middleware, its limits and
// its sessions, and builds the screen again with what [UseMutation] has then:
//
//   - After an error it is the answer, with the status of the error's [Code] and
//     what the visitor typed, checked and chose in the fields, but for passwords,
//     read-only fields and those that are not displayed.
//   - When it worked the browser is sent to where the router.Navigate of the
//     screen says, or to the same page again, which has what changed and no more
//     of the result: say thanks in another screen. To load it again sends
//     nothing twice.
//
// Such a form has at most 1000 fields, and comes from a page of this server
// only: the browser says so, and the form has a token that a cookie of the
// visitor has too. Without it, as after the cookies were deleted, the function is
// not called, and the page comes again with a [Forbidden] error that says to send
// it again. The token is each visitor's, so no cache on the way keeps a page with
// such a form, whatever its Head.MaxAge; the server does.
func SubmitTo[Req, Resp any](to MutationResult[Req, Resp]) tela.Prop {
	m := to.m
	if m == nil {
		panic("web: SubmitTo was given a zero MutationResult; use the one web.UseMutation returned")
	}
	d := m.d
	form, err := d.formOf()
	if err != nil {
		panic(fmt.Sprintf("web.SubmitTo(%s): %v; send another request with Mutate, in an OnSubmit", d.name, err))
	}
	return core.SubmitTo(&core.FormAction{
		Key:   formKey(d.name, m.at),
		Takes: form.Has,
		Files: form.Files(),
		Submit: func(fields []core.FormField, reset func()) {
			if to.IsPending {
				return
			}
			var req Req
			body, files, err := formRequest(form, fields)
			if err == nil {
				err = d.decodeRequest(body, &req)
			}
			if err == nil {
				err = d.putFiles(files, &req)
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

// formRequest returns the encoded request of a form, and its files, one for a
// name, for putFiles.
func formRequest(form *wire.Form, fields []core.FormField) (request []byte, files []core.FormField, _ error) {
	body, wrong := form.Encode(func(yield func(name, text string) bool) {
		for _, f := range fields {
			if f.File == nil && !yield(f.Name, f.Value) {
				return
			}
		}
	})
	for _, f := range fields {
		switch {
		case f.File == nil || !form.Has(f.Name):
		case !form.IsFile(f.Name):
			if wrong == nil {
				wrong = map[string]string{}
			}
			wrong[f.Name] = "takes no file"
		case !slices.ContainsFunc(files, func(is core.FormField) bool { return strings.EqualFold(is.Name, f.Name) }):
			files = append(files, f)
		}
	}
	if wrong != nil {
		var all []string
		for _, name := range slices.Sorted(maps.Keys(wrong)) {
			all = append(all, name+" "+wrong[name])
		}
		return nil, nil, &Error{Code: Invalid, Message: strings.Join(all, ", "), Fields: wrong}
	}
	return body, files, nil
}

// formKey names a form in a page: the function, and where in the tree the
// UseMutation of it is (core.PlaceInTree), which the page that answers the form
// has too, in whatever order its queries were answered.
func formKey(name, at string) string { return name + ":" + at }

// sentForm is a form that the browser sent, and what the function answered: err,
// or out.
type sentForm struct {
	core.SentForm
	token string // of the page that it was in
	out   []byte
	err   error
	// taken says that a UseMutation has it.
	taken bool
	temp  []string // the files on the disk
}

type sentKey struct{}

// sentTo returns the form that the page of ctx answers when it is one of m, nil
// for none.
func (m *mutation[Req, Resp]) sentTo(ctx context.Context) *sentForm {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(sentKey{}).(*sentForm)
	if s == nil || s.Key != formKey(m.d.name, m.at) {
		return nil
	}
	s.taken = true
	return s
}
