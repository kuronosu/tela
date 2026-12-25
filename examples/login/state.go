package main

import (
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/kit"
)

// card is the state of the card and what can be done with it: the form it
// shows, where its request is and what is typed. useCard makes it, and the
// views get it.
type card struct {
	Mode   Mode
	Status Status
	// Form is what the two forms edit, so the e-mail stays when the card
	// switches mode.
	Form *kit.Form[Values]
	// Bio and ShowPassword are Values that a control writes. They are here
	// because they outlive the form that shows them.
	//
	// Nothing here reads Bio in a build, so typing it builds nothing: its
	// field binds it whole and its counter reads it in an h.TextFn.
	Bio          *tela.Value[string]
	ShowPassword *tela.Value[bool]

	setMode   tela.Setter[Mode]
	setStatus tela.Setter[Status]
}

// useCard makes the state, seeded with what the fields of p say.
func useCard(p Page) card {
	mode, setMode := tela.UseState(p.Mode)
	status, setStatus := tela.UseState(p.Status)
	show := tela.UseValue(p.ShowPassword)
	bio := tela.UseValue(p.Initial.Bio)

	check := (*Values).CheckSignIn
	if mode == CreateAccount {
		check = (*Values).CheckCreate
	}
	form := kit.UseForm(p.Initial, check)
	tela.UseEffectDo(func() {
		if p.Submitted {
			form.Validate()
		}
	}, tela.Once)

	c := card{Mode: mode, Status: status, Form: form, Bio: bio, ShowPassword: show,
		setMode: setMode, setStatus: setStatus}
	c.useFakeServer()
	return c
}

// useFakeServer answers signInDelay after the request starts.
func (c card) useFakeServer() {
	// A delay of 0 cancels the timeout, and a change of delay restarts it, so
	// each attempt gets its own. The function is the latest build's, so it
	// judges what is typed at that moment.
	delay := time.Duration(0)
	if c.Loading() {
		delay = signInDelay
	}
	tela.UseTimeout(delay, func() {
		switch {
		case c.Mode == CreateAccount:
			c.setStatus.Set(Created)
		case c.Form.Latest().Accepts():
			c.setStatus.Set(SignedIn)
		default:
			c.setStatus.Set(Failed)
		}
	})
}

// Loading reports whether the request is in flight.
func (c card) Loading() bool { return c.Status == Loading }

// Send starts the request, for a form with nothing wrong.
func (c card) Send(Values) {
	if !c.Loading() {
		c.setStatus.Set(Loading)
	}
}

// Edited takes the alert of a rejected sign-in away.
func (c card) Edited() {
	if c.Status == Failed {
		c.setStatus.Set(Idle)
	}
}

// Restart empties the password and what the user was told; the rest stays.
func (c card) Restart() {
	v := c.Form.Latest()
	v.Password = ""
	c.Form.Reset(v)
	c.setStatus.Set(Idle)
}

// SwitchTo shows the other form, from a fresh start.
func (c card) SwitchTo(m Mode) {
	c.setMode.Set(m)
	c.Restart()
}
