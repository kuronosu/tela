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
	register := func(name, super string, protocols []string, fields []objc.FieldDef, methods []def) objc.Class {
		var ps []*objc.Protocol
		for _, p := range protocols {
			if v := objc.GetProtocol(p); v != nil {
				ps = append(ps, v)
			} else {
				errs = errors.Join(errs, errors.New("no protocol "+p))
			}
		}
		c, err := objc.RegisterClass(name, objc.GetClass(super), ps, fields, methods)
		errs = errors.Join(errs, err)
		return c
	}
	registerText(register)
	registerAccess(register)

	call := func(name string, fn func()) def {
		return def{Cmd: sel(name), Fn: func(objc.ID, objc.SEL, objc.ID) { fn() }}
	}
	register("TelaAppDelegate", "UIResponder", nil, nil, []def{
		{Cmd: sel("application:didFinishLaunchingWithOptions:"), Fn: func(_ objc.ID, _ objc.SEL, _, _ objc.ID) bool {
			app.launched()
			return true
		}},
		call("applicationDidBecomeActive:", func() { app.setFocused(true) }),
		call("applicationWillResignActive:", func() { app.setFocused(false) }),
		call("applicationDidEnterBackground:", func() { app.setShown(false) }),
		call("applicationWillEnterForeground:", func() { app.setShown(true) }),
	})

	var controller objc.Class
	press := func(name string, down bool) def {
		return def{Cmd: sel(name), Fn: func(self objc.ID, cmd objc.SEL, presses, event objc.ID) {
			if pass := app.presses(presses, down); pass != 0 {
				self.SendSuper2(controller, cmd, pass, event)
			}
		}}
	}
	// after calls the method of UIViewController first.
	after := func(name string, fn func()) def {
		return def{Cmd: sel(name), Fn: func(self objc.ID, cmd objc.SEL) {
			self.SendSuper(cmd)
			fn()
		}}
	}
	controller = register("TelaController", "UIViewController", nil, nil, []def{
		// Without a text field it gets the keys.
		{Cmd: sel("canBecomeFirstResponder"), Fn: func(objc.ID, objc.SEL) bool { return true }},
		{Cmd: sel("preferredStatusBarStyle"), Fn: func(objc.ID, objc.SEL) int { return app.statusBar() }},
		press("pressesBegan:withEvent:", true),
		press("pressesEnded:withEvent:", false),
		press("pressesCancelled:withEvent:", false),
		after("viewDidLayoutSubviews", func() { app.layout() }),
		after("viewSafeAreaInsetsDidChange", func() { app.layout() }),
		{Cmd: sel("traitCollectionDidChange:"), Fn: func(self objc.ID, cmd objc.SEL, old objc.ID) {
			self.SendSuper(cmd, old)
			if app.window != 0 {
				app.readSettings()
			}
		}},
		call("telaSettings:", func() { app.readSettings() }),
		call("telaAccess:", func() { app.readAccess() }),
		{Cmd: sel("telaTick:"), Fn: func(objc.ID, objc.SEL, objc.ID) { app.tick() }},
		{Cmd: sel("telaKeyboard:"), Fn: func(self objc.ID, _ objc.SEL, note objc.ID) {
			info := send(note, "userInfo")
			end := send(info, "objectForKey:", nsString("UIKeyboardFrameEndUserInfoKey"))
			root := send(self, "view")
			r := objc.Send[cgRect](root, sel("convertRect:fromView:"), objc.Send[cgRect](end, sel("CGRectValue")), objc.ID(0))
			top := objc.Send[cgRect](root, sel("bounds")).H
			if r.H > 0 {
				top = min(top, r.Y)
			}
			app.moveKeys(top,
				objc.Send[float64](send(info, "objectForKey:", nsString("UIKeyboardAnimationDurationUserInfoKey")), sel("doubleValue")),
				objc.Send[int](send(info, "objectForKey:", nsString("UIKeyboardAnimationCurveUserInfoKey")), sel("integerValue")))
		}},
	})

	touch := func(name string, a platform.PointerAction) def {
		return def{Cmd: sel(name), Fn: func(_ objc.ID, _ objc.SEL, touches, _ objc.ID) { app.touch(a, touches) }}
	}
	var view objc.Class
	methods := append(textMethods(), menuMethods(func() objc.Class { return view })...)
	view = register("TelaView", "UIView", []string{"UITextInput"}, nil, append(append(methods, containerMethods()...),
		touch("touchesBegan:withEvent:", platform.PointerDown),
		touch("touchesMoved:withEvent:", platform.PointerMove),
		touch("touchesEnded:withEvent:", platform.PointerUp),
		touch("touchesCancelled:withEvent:", platform.PointerCancel),
	))
	var menu objc.Class
	menu = register("TelaMenuView", "UIView", nil, nil, append(menuMethods(func() objc.Class { return menu }),
		def{Cmd: sel("canBecomeFirstResponder"), Fn: func(objc.ID, objc.SEL) bool { return true }},
		def{Cmd: sel("pointInside:withEvent:"), Fn: func(_ objc.ID, _ objc.SEL, _ cgPoint, _ objc.ID) bool { return false }},
	))
	return errs
}

// lateClass returns the class name, an NSObject that it registers when first
// asked, for the services that few apps use. A program knows a protocol only if
// a class of the system has it, so it is not an error that there is none: a
// delegate is asked for its methods.
func lateClass(name, protocol string, methods []objc.MethodDef) (objc.ID, error) {
	if c := class(name); c != 0 {
		return c, nil
	}
	var ps []*objc.Protocol
	if p := objc.GetProtocol(protocol); p != nil {
		ps = append(ps, p)
	}
	c, err := objc.RegisterClass(name, objc.GetClass("NSObject"), ps, nil, methods)
	return objc.ID(c), err
}
