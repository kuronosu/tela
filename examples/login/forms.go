package main

import (
	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/examples/login/icons"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/kit"
)

// SignInForm is the "Welcome back" form: an e-mail, a password, "Remember
// me", the Sign in button and the other ways in.
type SignInForm struct{ Card card }

func (p SignInForm) Build() tela.Node {
	c := p.Card
	return Fragment(
		Header{Title: "Welcome back", Description: "Sign in to your account to continue."},
		If(c.Status == Failed, kit.Alert{
			Variant: kit.Destructive, Icon: icons.CircleAlert,
			Class:       "border-destructive/30 bg-destructive/5 text-[oklch(0.55_0.235_27.3)] dark:bg-destructive/10 dark:text-destructive",
			Title:       "Incorrect e-mail or password",
			Description: "Check your details and try again. The demo password is " + demoPassword + ".",
		}),
		Form(Class("flex flex-col gap-5"),
			// Enter in a field and the Sign in button both land here, which
			// shows the errors or sends the form.
			c.Form.OnSubmit(c.Send),
			// OnChange bubbles, so one handler sees every text field.
			OnChange(c.Edited),

			EmailField{Email: c.Form.Field(email), AutoFocus: true},
			PasswordField{Password: c.Form.Field(password), Show: c.ShowPassword},
			RememberRow{On: c.Form.Field(func(v *Values) *bool { return &v.Remember })},
			SubmitButton{Label: "Sign in", LoadingLabel: "Signing in…", Loading: c.Loading()},
		),
		Alternatives{Disabled: c.Loading()},
		ModeSwitch{
			Prompt: "Don't have an account? ", Label: "Sign up", AriaLabel: "Sign up for an account",
			OnClick: func() { c.SwitchTo(CreateAccount) },
		},
	)
}

// CreateForm is the "Create your account" form: a display name, an e-mail, a
// password with a strength meter, a bio and the terms.
type CreateForm struct{ Card card }

func (p CreateForm) Build() tela.Node {
	c := p.Card
	return Fragment(
		Header{Title: "Create your account"},
		Form(Class("flex flex-col gap-4"),
			c.Form.OnSubmit(c.Send),

			NameField{Name: c.Form.Field(func(v *Values) *string { return &v.Name })},
			EmailField{Email: c.Form.Field(email)},
			PasswordField{Password: c.Form.Field(password), Show: c.ShowPassword, New: true},
			BioField{Bio: c.Bio},
			TermsField{On: c.Form.Field(func(v *Values) *bool { return &v.Terms })},
			SubmitButton{Label: "Create account", LoadingLabel: "Creating account…", Loading: c.Loading()},
		),
		ModeSwitch{
			Prompt: "Already have an account? ", Label: "Sign in", AriaLabel: "Sign in to your account",
			OnClick: func() { c.SwitchTo(SignIn) },
		},
	)
}

// email and password are the fields that both forms edit.
func email(v *Values) *string    { return &v.Email }
func password(v *Values) *string { return &v.Password }
