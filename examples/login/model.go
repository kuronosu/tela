package main

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/kuronosu/tela/form"
)

// demoPassword is the only password the fake sign-in accepts, with any
// well-formed e-mail. The wrong-password alert says so.
const demoPassword = "weave-2026"

// signInDelay is how long the fake request takes, to sign in or to create an
// account: long enough to see the spinner, short enough not to be annoying.
const signInDelay = 1500 * time.Millisecond

// minPassword is the shortest password a new account accepts.
const minPassword = 8

// bioLimit is the length of the bio in UTF-16 code units, the unit of
// HTML's maxlength and of h.MaxLength ("😀" counts 2).
const bioLimit = 160

// Mode is what the card asks for: the page has no routes, so the link under
// the form switches the same card between the two.
type Mode int

const (
	// SignIn is the "Welcome back" form: the zero value.
	SignIn Mode = iota
	// CreateAccount is the longer form for a new account.
	CreateAccount
)

// Status is where the request of the current mode is.
type Status int

const (
	// Idle is the form waiting for the user: the zero value.
	Idle Status = iota
	// Loading is the request in flight: the button shows a spinner.
	Loading
	// Failed is a rejected sign-in: the alert above the form says why.
	Failed
	// SignedIn replaces the sign-in form with a welcome.
	SignedIn
	// Created replaces the Create account form with a confirmation.
	Created
)

// Values is what the form holds. Page.Initial uses it to start a preview in
// any state; a real window starts with the zero Values. Sign in reads the
// e-mail, the password and Remember; Create account reads the e-mail, the
// password, Name, Bio and Terms.
type Values struct {
	Email    string
	Password string
	Remember bool
	Name     string
	Bio      string
	Terms    bool
}

// emailPattern is the "valid e-mail address" of the HTML standard, the same
// syntax h.Type("email") checks for the invalid: variant.
var emailPattern = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@" +
	"[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?" +
	"(?:\\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$")

// CheckSignIn says what is wrong with the sign-in form. The two forms share the
// Values and not the rules: here a password only has to be typed.
func (v *Values) CheckSignIn(e *form.Errors) {
	v.checkEmail(e)
	if v.Password == "" {
		e.Add(&v.Password, "Enter your password.")
	}
}

// CheckCreate says what is wrong with the Create account form.
func (v *Values) CheckCreate(e *form.Errors) {
	if strings.TrimSpace(v.Name) == "" {
		e.Add(&v.Name, "Enter your name.")
	}
	v.checkEmail(e)
	if len(v.Password) < minPassword {
		e.Add(&v.Password, "Use at least 8 characters.")
	}
	if !v.Terms {
		e.Add(&v.Terms, "Accept the terms to continue.")
	}
}

func (v *Values) checkEmail(e *form.Errors) {
	switch {
	case strings.TrimSpace(v.Email) == "":
		e.Add(&v.Email, "Enter your e-mail address.")
	case !emailPattern.MatchString(v.Email):
		e.Add(&v.Email, "Enter a valid e-mail address, like you@telaui.dev.")
	}
}

// Accepts is the fake server: it checks what it got with the rules of the
// screen, and knows one password.
func (v Values) Accepts() bool {
	return form.Check(&v, (*Values).CheckSignIn).Len() == 0 && v.Password == demoPassword
}

// Strength rates a password from 0 (empty) to 4: one point each for the
// minimum length, a digit, upper and lower case, and a symbol or 12
// characters (at least 1 for any non-empty password).
func Strength(p string) int {
	if p == "" {
		return 0
	}
	var lower, upper, digit, other bool
	for _, r := range p {
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		default:
			other = true
		}
	}
	score := 0
	if len(p) >= minPassword {
		score++
	}
	if digit {
		score++
	}
	if lower && upper {
		score++
	}
	if other || len(p) >= 12 {
		score++
	}
	return max(score, 1)
}

// units is the length of s in UTF-16 code units.
func units(s string) int { return len(utf16.Encode([]rune(s))) }
