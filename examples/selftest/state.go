package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/form"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/i18n"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/semantics"
	"github.com/kuronosu/tela/kit"
	"github.com/kuronosu/tela/router"
)

// trail is what happened, in order, from any goroutine.
type trail struct {
	mu   sync.Mutex
	list []string
}

func (l *trail) add(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, fmt.Sprintf(format, args...))
}

// wants waits until the trail is as long as want, and compares them.
func (l *trail) wants(t *T, what, want string) {
	var got []string
	t.wait(what, func() bool {
		l.mu.Lock()
		defer l.mu.Unlock()
		got = slices.Clone(l.list)
		return len(got) > strings.Count(want, ", ")
	})
	equal(t, what, strings.Join(got, ", "), want)
}

// plain is a button without a look, for what a check taps.
func plain(id string, do func()) tela.Node {
	return Button(TestID(id), Class("h-10 px-3 border rounded-md"), OnClick(do), Text(id))
}

func stack(children ...tela.Child) tela.Node {
	return Div(Class("p-4 flex flex-col items-start gap-2"), Fragment(children...))
}

func plusOne(n int) int { return n + 1 }

var ctxName = tela.CreateContext("default")

type ctxReader struct{ id string }

func (c ctxReader) Build() tela.Node { return Div(TestID(c.id), Text(tela.UseContext(ctxName))) }

// ctxMiddle does not build again when its parent does.
type ctxMiddle struct{}

func (ctxMiddle) Build() tela.Node { return ctxReader{"inside"} }

// tally counts its own taps.
type tally struct{ name string }

func (c tally) Build() tela.Node {
	n, set := tela.UseState(0)
	return Button(TestID(c.name), Class("h-10 px-3 border"), OnClick(func() { set.Update(plusOne) }), Textf("%s %d", c.name, n))
}

//go:embed locales/*.json
var catalogs embed.FS

func translated() tela.Node {
	t, f := i18n.UseT(), i18n.UseFormatter()
	return stack(
		Div(TestID("files"), Text(t("files", "count", 0)+" | "+t("files", "count", 1)+" | "+t("files", "count", 3))),
		Div(TestID("number"), Text(f.Number(1234567.5))),
		Div(TestID("date"), Text(f.Date(time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC), i18n.Long))))
}

type signup struct{ Email string }

func signupForm() tela.Node {
	sent, setSent := tela.UseState("")
	f := kit.UseForm(signup{}, func(s *signup, e *form.Errors) {
		if !strings.Contains(s.Email, "@") {
			e.Add(&s.Email, "Write a full address.")
		}
	})
	email := f.Field(func(s *signup) *string { return &s.Email })
	return Form(Class("p-4 flex flex-col gap-3"), TestID("form"), f.OnSubmit(func(s signup) { setSent.Set(s.Email) }),
		kit.Field{Label: "E-mail", Error: email.Error(), Children: kit.Input{Bind: email}},
		kit.Button{Type: "submit", Text: "Send"},
		Div(TestID("sent"), Text(sent)))
}

func homeScreen() tela.Node {
	return stack(Div(TestID("at"), Text(router.UseLocation().Path)), router.Link{To: "/note/7", Class: "underline py-2", Text: "Open note 7"})
}

func noteScreen() tela.Node {
	nav := router.UseNavigate()
	return stack(Div(TestID("at"), Textf("note %s", router.UseParams()["id"])), plain("back", nav.Back))
}

// counted shows a number, and counts its builds.
func counted(p countedProps) tela.Node {
	p.builds.Add(1)
	return Div(TestID(p.id), Textf("%d", p.n))
}

type countedProps struct {
	id     string
	n      int
	builds *atomic.Int32
}

// stateChecks are of hooks and components.
var stateChecks = []check{
	{name: "UseState: Set, Update, a goroutine", run: func(t *T) {
		t.show(tela.C(func() tela.Node {
			n, set := tela.UseState(0)
			return stack(Div(TestID("n"), Textf("%d", n)),
				plain("set", func() { set.Set(10) }),
				plain("twice", func() { set.Update(plusOne); set.Update(plusOne) }),
				plain("go", func() { go set.Update(plusOne) }))
		}))
		t.tap("#set")
		t.expect("#n", "10")
		t.tap("#twice")
		t.expect("#n", "12")
		t.tap("#go")
		t.expect("#n", "13")
	}},
	{name: "UseReducer", run: func(t *T) {
		reduce := func(s []string, a string) []string {
			if a == "clear" {
				return nil
			}
			return append(slices.Clone(s), a)
		}
		t.show(tela.C(func() tela.Node {
			s, d := tela.UseReducer(reduce, []string{"a"})
			return stack(Div(TestID("s"), Text(strings.Join(s, " "))),
				plain("two", func() { d.Dispatch("b"); d.Dispatch("c") }),
				plain("clear", func() { d.Dispatch("clear") }))
		}))
		t.tap("#two")
		t.expect("#s", "a b c")
		t.tap("#clear")
		t.expect("#s", "")
	}},
	{name: "a context reaches its readers", run: func(t *T) {
		t.show(tela.C(func() tela.Node {
			v, set := tela.UseState("one")
			return stack(ctxReader{"outside"}, ctxName.Provider(v, ctxMiddle{}), plain("change", func() { set.Set("two") }))
		}))
		t.expect("#outside", "default")
		t.expect("#inside", "one")
		t.tap("#change")
		t.expect("#inside", "two")
	}},
	{name: "UseMemo, UseCallback and UseRef", run: func(t *T) {
		var computes atomic.Int32
		t.show(tela.C(func() tela.Node {
			n, setN := tela.UseState(2)
			other, setOther := tela.UseState(0)
			heard, setHeard := tela.UseState(0)
			square := tela.UseMemo(func() int { computes.Add(1); return n * n }, n)
			builds := tela.UseRef(0)
			builds.Current++
			read := tela.UseCallback(func() int { return other })
			first := tela.UseRef(read)
			return stack(Div(TestID("v"), Textf("%d %d %t %d", square, builds.Current, read == first.Current, heard)),
				plain("other", func() { setOther.Set(7) }),
				plain("dep", func() { setN.Set(3) }),
				plain("call", func() { setHeard.Set(first.Current.Fn()()) }))
		}))
		t.expect("#v", "4 1 true 0")
		t.tap("#other")
		t.expect("#v", "4 2 true 0")
		equal(t, "computed with other state", computes.Load(), 1)
		t.tap("#dep")
		t.expect("#v", "9 3 true 0")
		equal(t, "computed with its dependency", computes.Load(), 2)
		t.tap("#call")
		t.expect("#v", "9 4 true 7")
	}},
	{name: "effects run and clean up in order", run: func(t *T) {
		var log trail
		child := func() tela.Node {
			dep, setDep := tela.UseState(1)
			other, setOther := tela.UseState(0)
			tela.UseEffect(func() func() {
				log.add("run %d", dep)
				return func() { log.add("clean %d", dep) }
			}, dep)
			tela.UseMount(func() func() {
				log.add("mount")
				return func() { log.add("unmount") }
			})
			return Div(Class("flex gap-2"), Textf("%d %d", dep, other),
				plain("other", func() { setOther.Update(plusOne) }), plain("dep", func() { setDep.Set(2) }))
		}
		t.show(tela.C(func() tela.Node {
			on, set := tela.UseState(true)
			return stack(plain("gone", func() { set.Set(false) }), If(on, tela.C(child)))
		}))
		log.wants(t, "at first", "run 1, mount")
		t.tap("#other")
		t.tap("#dep")
		t.tap("#gone")
		log.wants(t, "the effects", "run 1, mount, clean 1, run 2, clean 2, unmount")
	}},
	{name: "a layout effect comes before an effect", run: func(t *T) {
		var log trail
		t.show(tela.C(func() tela.Node {
			box := tela.UseElementRef()
			tela.UseEffect(func() func() { log.add("effect"); return nil }, tela.Once)
			tela.UseLayoutEffect(func() func() {
				b := box.Bounds()
				log.add("layout %.0fx%.0f", b.Width, b.Height)
				return nil
			}, tela.Once)
			return Div(Ref(box), Class("w-[120px] h-[30px]"))
		}))
		log.wants(t, "the order", "layout 120x30, effect")
	}},
	{name: "UseAsync: result, error and cancel", run: func(t *T) {
		var cancelled atomic.Bool
		t.show(tela.C(func() tela.Node {
			key, set := tela.UseState("a")
			r := tela.UseAsync(func(ctx context.Context) (string, error) {
				switch key {
				case "bad":
					return "", errors.New("broken")
				case "slow":
					<-ctx.Done()
					cancelled.Store(true)
					return "", ctx.Err()
				}
				return "got " + key, nil
			}, key)
			says := r.Data
			switch {
			case r.Err != nil:
				says = r.Err.Error()
			case r.Loading:
				says = "loading"
			}
			return stack(Div(TestID("r"), Text(says)),
				plain("bad", func() { set.Set("bad") }), plain("slow", func() { set.Set("slow") }), plain("b", func() { set.Set("b") }))
		}))
		t.expect("#r", "got a")
		t.tap("#bad")
		t.expect("#r", "broken")
		t.tap("#slow")
		t.expect("#r", "loading")
		t.tap("#b")
		t.expect("#r", "got b")
		t.wait("the slow run is cancelled", cancelled.Load)
	}},
	{name: "UseGo ends with its component", run: func(t *T) {
		var started, ended atomic.Int32
		child := func() tela.Node {
			tela.UseGo(func(ctx context.Context) {
				started.Add(1)
				<-ctx.Done()
				ended.Add(1)
			}, tela.Once)
			return Text("running")
		}
		t.show(tela.C(func() tela.Node {
			on, set := tela.UseState(true)
			return stack(plain("gone", func() { set.Set(false) }), If(on, tela.C(child)))
		}))
		t.wait("the goroutine starts", func() bool { return started.Load() == 1 })
		equal(t, "ended while mounted", ended.Load(), 0)
		t.tap("#gone")
		t.wait("its context ends", func() bool { return ended.Load() == 1 })
	}},
	{name: "UseInterval and UseTimeout", run: func(t *T) {
		var runs atomic.Int32
		t.show(tela.C(func() tela.Node {
			n, setN := tela.UseState(0)
			late, setLate := tela.UseState("no")
			d := 20 * time.Millisecond
			if n >= 3 {
				d = 0
			}
			tela.UseInterval(d, func() { runs.Add(1); setN.Update(plusOne) })
			tela.UseTimeout(50*time.Millisecond, func() { setLate.Update(func(s string) string { return s + ", once" }) })
			return stack(Div(TestID("n"), Textf("%d", n)), Div(TestID("late"), Text(late)))
		}))
		t.wait("three runs", func() bool { return runs.Load() >= 3 })
		t.expect("#late", "no, once")
		t.wait("no timer is left", func() (none bool) {
			t.ui(func(h *core.Host) {
				none = !slices.ContainsFunc(h.Tree().Pending(h.Now()), func(p core.PendingItem) bool { return p.Kind == core.PendingTimer })
			})
			return none
		})
		// Where a frame takes longer than the interval, it runs again before the
		// build that stops it. Each run counts, and none comes after.
		ran := runs.Load()
		t.expect("#n", fmt.Sprint(ran))
		time.Sleep(60 * time.Millisecond)
		equal(t, "runs once it stopped", runs.Load(), ran)
	}},
	{name: "UseDebounced waits for quiet", run: func(t *T) {
		var log trail
		t.show(tela.C(func() tela.Node {
			v, set := tela.UseState(0)
			settled := tela.UseDebounced(v, 300*time.Millisecond)
			tela.UseEffect(func() func() { log.add("%d", settled); return nil }, settled)
			return stack(Div(TestID("v"), Textf("%d %d", v, settled)),
				plain("type", func() {
					go func() {
						for i := 1; i <= 5; i++ {
							set.Set(i)
							time.Sleep(10 * time.Millisecond)
						}
					}()
				}))
		}))
		t.tap("#type")
		t.expect("#v", "5 5")
		log.wants(t, "the values that settled", "0, 5")
	}},
	{name: "a keyed list keeps its state", run: func(t *T) {
		t.show(tela.C(func() tela.Node {
			reversed, set := tela.UseState(false)
			names := []string{"a", "b", "c"}
			if reversed {
				slices.Reverse(names)
			}
			return stack(MapKeyed(names, func(s string) string { return s }, func(s string) tela.Node { return tally{s} }),
				plain("reverse", func() { set.Set(true) }))
		}))
		t.tap("#b")
		t.tap("#b")
		t.tap("#a")
		t.tap("#reverse")
		t.expect("#a", "a 1")
		t.expect("#b", "b 2")
		t.expect("#c", "c 0")
		if c, a := t.box("#c"), t.box("#a"); c.Y >= a.Y {
			t.errorf("c is at %.0f and a at %.0f, want c first", c.Y, a.Y)
		}
	}},
	{name: "CP skips what did not change", run: func(t *T) {
		var same, other atomic.Int32
		t.show(tela.C(func() tela.Node {
			n, set := tela.UseState(0)
			return stack(tela.CP(counted, countedProps{"fixed", 1, &same}), tela.CP(counted, countedProps{"moving", n, &other}), plain("add", func() { set.Update(plusOne) }))
		}))
		t.tap("#add")
		t.tap("#add")
		t.expect("#moving", "2")
		equal(t, "builds with the same props", same.Load(), 1)
		equal(t, "builds with new props", other.Load(), 3)
	}},
	{name: "a portal escapes a clip", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			return Div(TestID("clip"), Class("w-[40px] h-[40px] overflow-hidden"),
				Portal(Button(TestID("out"), AriaLabel("Out"), Class("fixed left-4 top-[240px] w-[160px] h-12 bg-[#ff0000]"), OnClick(func() { say("tapped") }))))
		}))
		clip, out := t.box("#clip"), t.box("#out")
		if out.Y < clip.Y+clip.H || out.W != 160 {
			t.errorf("the portal's button is at %v, the clip at %v", out, clip)
		}
		t.painted("#out", 0.5, 0.5, rgb(0xff0000))
		t.tap("#out")
		t.expect("#said", "tapped")
	}},
	{name: "tela.Post from a goroutine", run: func(t *T) {
		t.show(said(func(say func(string)) tela.Node {
			return plain("post", func() {
				go func() {
					var got []int // the UI thread's
					for i := range 100 {
						tela.Post(func() { got = append(got, i) })
					}
					tela.Post(func() { say(fmt.Sprint(len(got), " in order: ", slices.IsSorted(got))) })
				}()
			})
		}))
		t.tap("#post")
		t.expect("#said", "100 in order: true")
	}},
	{name: "UseValue changes without a build", run: func(t *T) {
		var builds atomic.Int32
		var value atomic.Pointer[tela.Value[int]]
		t.show(tela.C(func() tela.Node {
			v := tela.UseValue(40)
			value.Store(v)
			builds.Add(1)
			return stack(Div(TestID("bar"), Class("h-4 bg-[#ff0000]"), Style(tela.WidthFn(func() float32 { return float32(v.Get()) }))),
				Div(TestID("n"), TextFn(func() string { return fmt.Sprint(v.Get()) })))
		}))
		value.Load().Set(200)
		t.frame()
		about(t, "the bar", t.box("#bar").W, 200)
		t.expect("#n", "200")
		equal(t, "builds", builds.Load(), 1)
	}},
	{name: "a form's rule shows its error", run: func(t *T) {
		const wrong = "Write a full address."
		t.show(tela.C(signupForm))
		t.tap("button Send")
		if s := t.text("#form"); !strings.Contains(s, wrong) {
			t.errorf("an empty form says %q", s)
		}
		if !t.el("textbox E-mail").Has(semantics.StateInvalid) {
			t.errorf("the field is not invalid")
		}
		t.tap("textbox E-mail")
		t.typeText("ana@example.com")
		if s := t.text("#form"); strings.Contains(s, wrong) {
			t.errorf("the error stays after a good address")
		}
		t.tap("button Send")
		t.expect("#sent", "ana@example.com")
	}},
	{name: "a router: a link and back", run: func(t *T) {
		t.show(router.Router{Children: router.Routes(
			router.Route{Path: "/note/:id", Element: tela.C(noteScreen)},
			router.Route{Path: "*", Element: tela.C(homeScreen)},
		)})
		at := t.text("#at")
		t.tap("link Open note 7")
		t.expect("#at", "note 7")
		t.tap("#back")
		t.expect("#at", at)
		t.tap("link Open note 7")
		for _, a := range []platform.KeyAction{platform.KeyPress, platform.KeyRelease} { // Android's Back
			t.send(platform.KeyEvent{Action: a, Code: platform.CodeBrowserBack, Key: platform.KeyBrowserBack})
		}
		t.frame()
		t.expect("#at", at)
	}},
	{name: "i18n: plural, number and date", run: func(t *T) {
		t.must("the catalogs", i18n.Load(catalogs, "locales/*.json"))
		var lang atomic.Pointer[tela.Setter[string]]
		t.show(tela.C(func() tela.Node {
			tag, set := tela.UseState("en-US")
			lang.Store(&set)
			return i18n.Provider(tag, tela.C(translated))
		}))
		t.expect("#files", "No files | 1 file | 3 files")
		t.expect("#number", "1,234,567.5")
		t.expect("#date", "March 5, 2026")
		lang.Load().Set("es-ES")
		t.frame()
		t.expect("#files", "Sin archivos | 1 archivo | 3 archivos")
		t.expect("#number", "1.234.567,5")
		t.expect("#date", "5 de marzo de 2026")
	}},
}
