package web

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
)

// Code says what kind of failure an [Error] is. It is an error itself: a
// handler can return one alone, and errors.Is finds it in what [QueryFunc]
// returns, in process or from a server:
//
//	if errors.Is(err, web.NotFound) { ... }
//
// An app may add codes of its own ("quota_exceeded"); a server answers them
// with the status 400.
type Code string

const (
	// Invalid: the request makes no sense or does not pass a check. Say which
	// field in Error.Fields.
	Invalid Code = "invalid"
	// Unauthorized: there is no session, or it ended. Ask the user to sign in.
	Unauthorized Code = "unauthorized"
	// Forbidden: the user may not do this, signed in or not.
	Forbidden Code = "forbidden"
	// NotFound: there is no such thing.
	NotFound Code = "not_found"
	// Conflict: it was changed meanwhile, or exists already.
	Conflict Code = "conflict"
	// TooLarge: the request is over the function's limit ([MaxRequest]).
	TooLarge Code = "too_large"
	// TooMany: too many requests in little time. Try later.
	TooMany Code = "too_many"
	// Internal: a failure of the server that the client cannot do anything
	// about. Its cause is in the server's log only.
	Internal Code = "internal"
	// Unavailable: the server could not be reached, or is starting or
	// overloaded. Try again.
	Unavailable Code = "unavailable"
	// TimedOut: it took longer than the function's limit ([Timeout]).
	TimedOut Code = "timeout"
	// Unimplemented: the server does not have the function. It is another
	// version of the program, or its handler is missing.
	Unimplemented Code = "unimplemented"
)

// codeInfo has the HTTP status of a code and the message of an Error without
// one.
var codeInfo = map[Code]struct {
	status  int
	message string
}{
	Invalid:       {400, "the request is not valid"},
	Unauthorized:  {401, "sign in to continue"},
	Forbidden:     {403, "you may not do this"},
	NotFound:      {404, "not found"},
	Conflict:      {409, "it was changed meanwhile"},
	TooLarge:      {413, "it is too large"},
	TooMany:       {429, "too many requests; try again later"},
	Internal:      {500, "internal error"},
	Unavailable:   {503, "the server cannot be reached; try again"},
	TimedOut:      {504, "the server took too long; try again"},
	Unimplemented: {404, "the server does not have this function"},
}

// Error returns a short text for people, such as "not found".
func (c Code) Error() string {
	if i, ok := codeInfo[c]; ok {
		return i.message
	}
	return strings.ReplaceAll(string(c), "_", " ")
}

// status is the HTTP status that an error of code c is answered with.
func (c Code) status() int {
	if i, ok := codeInfo[c]; ok {
		return i.status
	}
	return 400
}

// codeOfStatus is the code of an answer that is not web.Handler's own: a
// proxy's, or another server's.
func codeOfStatus(status int) Code {
	switch status {
	case 400, 422:
		return Invalid
	case 401:
		return Unauthorized
	case 403:
		return Forbidden
	case 404, 405, 501:
		return Unimplemented
	case 409:
		return Conflict
	case 413:
		return TooLarge
	case 429:
		return TooMany
	case 502, 503:
		return Unavailable
	case 504:
		return TimedOut
	}
	return Internal
}

// Error is an error that a handler chooses to show to whoever called it. It
// crosses from the server to the client whole, and errors.As and errors.Is
// (with its [Code]) find it there. Any other error of a handler is logged where
// the handler runs, and its caller gets an [Internal] one that says nothing
// about it but the reference to look for in the log.
type Error struct {
	// Code says what kind of failure it is.
	Code Code `json:"code"`
	// Message is a sentence for the user. Empty: the code's own.
	Message string `json:"message"`
	// Fields has a message for each field of a form that is wrong, by the
	// name that the app gives it: for kit.Form.Refuse to show them, the name in
	// the JSON of the request, as form.Errors.Fields has it. Optional.
	Fields map[string]string `json:"fields,omitempty"`
}

// Errorf returns an [*Error] with a message made as fmt.Sprintf does. An error
// given with %w is not wrapped: what a client sees is the message alone.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Errorf(format, args...).Error()}
}

// Error returns the message.
func (e *Error) Error() string {
	if e.Message == "" {
		return e.Code.Error()
	}
	return e.Message
}

// FieldErrors returns Fields, for kit.Form.Refuse, which shows each message at
// its field.
func (e *Error) FieldErrors() map[string]string { return e.Fields }

// Is matches the error's [Code].
func (e *Error) Is(target error) bool {
	c, ok := target.(Code)
	return ok && c == e.Code
}

// public returns what the caller of function name gets for err: the *Error or
// the Code in its chain, else an opaque one, with err in the log.
func public(name string, err error) *Error {
	var e *Error
	if errors.As(err, &e) && e != nil {
		out := &Error{Code: e.Code, Message: e.Error(), Fields: e.Fields}
		if out.Code == "" {
			out.Code = Internal
		}
		return out
	}
	var c Code
	if errors.As(err, &c) {
		return &Error{Code: c, Message: c.Error()}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		logWarn("web: "+name+" took too long", "error", err)
		return &Error{Code: TimedOut, Message: TimedOut.Error()}
	}
	return internal(name, "error", err)
}

// internal logs what went wrong in function name and returns the error that
// says nothing of it but where to look.
func internal(name, what string, cause any) *Error {
	ref := fmt.Sprintf("%08X", rand.Uint32())
	logError("web: "+name+" failed", what, cause, "reference", ref)
	return &Error{Code: Internal, Message: "internal error (reference " + ref + ")"}
}
