//go:build cgobindings

package uikit

import (
	"errors"

	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
)

// The selectors of the paths a frame or a touch takes.
var (
	selAllObjects     = sel("allObjects")
	selCount          = sel("count")
	selObjectAtIndex  = sel("objectAtIndex:")
	selLocationInView = sel("locationInView:")
	selTimestamp      = sel("timestamp")
	selSetPaused      = sel("setPaused:")
	selDuration       = sel("duration")
	selSetContents    = sel("setContents:")
)

func registerClasses() error {
	type def = objc.MethodDef
	var errs error
	register := func(name, super string, protocols []string, methods []def) {
		var ps []*objc.Protocol
		for _, p := range protocols {
			if v := objc.GetProtocol(p); v != nil {
				ps = append(ps, v)
			} else {
				errs = errors.Join(errs, errors.New("no protocol "+p))
			}
		}
		_, err := objc.RegisterClass(name, objc.GetClass(super), ps, nil, methods)
		errs = errors.Join(errs, err)
	}

	call := func(name string, fn func()) def {
		return def{Cmd: sel(name), Fn: func(objc.ID, objc.SEL, objc.ID) { fn() }}
	}
	register("TelaAppDelegate", "UIResponder", nil, []def{
		{Cmd: sel("application:didFinishLaunchingWithOptions:"), Fn: func(_ objc.ID, _ objc.SEL, _, _ objc.ID) bool {
			app.launched()
			return true
		}},
		call("applicationDidBecomeActive:", func() { app.setFocused(true) }),
		call("applicationWillResignActive:", func() { app.setFocused(false) }),
		call("applicationDidEnterBackground:", func() { app.setShown(false) }),
		call("applicationWillEnterForeground:", func() { app.setShown(true) }),
	})

	// after calls the method of UIViewController first.
	after := func(name string, fn func()) def {
		return def{Cmd: sel(name), Fn: func(self objc.ID, cmd objc.SEL) {
			self.SendSuper(cmd)
			fn()
		}}
	}
	register("TelaController", "UIViewController", nil, []def{
		after("viewDidLayoutSubviews", func() { app.layout() }),
		after("viewSafeAreaInsetsDidChange", func() { app.layout() }),
		{Cmd: sel("traitCollectionDidChange:"), Fn: func(self objc.ID, cmd objc.SEL, old objc.ID) {
			self.SendSuper(cmd, old)
			if app.window != 0 {
				app.readDark()
			}
		}},
		{Cmd: sel("telaTick:"), Fn: func(objc.ID, objc.SEL, objc.ID) { app.tick() }},
		{Cmd: sel("telaKeyboard:"), Fn: func(self objc.ID, _ objc.SEL, note objc.ID) {
			end := send(send(note, "userInfo"), "objectForKey:", nsString("UIKeyboardFrameEndUserInfoKey"))
			root := send(self, "view")
			r := objc.Send[cgRect](root, sel("convertRect:fromView:"), objc.Send[cgRect](end, sel("CGRectValue")), objc.ID(0))
			app.keyboard = 0
			if r.H > 0 && r.Y < objc.Send[cgRect](root, sel("bounds")).H {
				app.keyboard = r.Y
			}
			app.layout()
		}},
	})

	touch := func(name string, a platform.PointerAction) def {
		return def{Cmd: sel(name), Fn: func(_ objc.ID, _ objc.SEL, touches, _ objc.ID) { app.touch(a, touches) }}
	}
	// text is the field with the focus, or the zero value.
	text := func() platform.TextInputState {
		if w := app.open(); w != nil && w.text != nil {
			return *w.text
		}
		return platform.TextInputState{}
	}
	register("TelaView", "UIView", []string{"UIKeyInput"}, []def{
		touch("touchesBegan:withEvent:", platform.PointerDown),
		touch("touchesMoved:withEvent:", platform.PointerMove),
		touch("touchesEnded:withEvent:", platform.PointerUp),
		touch("touchesCancelled:withEvent:", platform.PointerCancel),

		{Cmd: sel("canBecomeFirstResponder"), Fn: func(objc.ID, objc.SEL) bool {
			w := app.open()
			return w != nil && w.text != nil
		}},
		{Cmd: sel("hasText"), Fn: func(objc.ID, objc.SEL) bool { return true }},
		{Cmd: sel("insertText:"), Fn: func(_ objc.ID, _ objc.SEL, s objc.ID) { app.insert(goString(s)) }},
		{Cmd: sel("deleteBackward"), Fn: func(objc.ID, objc.SEL) {
			app.press(platform.CodeBackspace, platform.KeyBackspace)
		}},
		{Cmd: sel("keyboardType"), Fn: func(objc.ID, objc.SEL) int { return keyboardType(text().Purpose) }},
		{Cmd: sel("returnKeyType"), Fn: func(objc.ID, objc.SEL) int {
			const plain, search, done = 0, 6, 9
			switch st := text(); {
			case st.Multiline:
				return plain
			case st.Purpose == platform.TextPurposeSearch:
				return search
			}
			return done
		}},
		{Cmd: sel("isSecureTextEntry"), Fn: func(objc.ID, objc.SEL) bool {
			return text().Purpose == platform.TextPurposePassword
		}},
	})
	return errs
}
