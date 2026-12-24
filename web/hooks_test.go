//go:build !js

package web_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kuronosu/tela"
	. "github.com/kuronosu/tela/h"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/platform/headless"
	"github.com/kuronosu/tela/internal/testutil/rawwin"
	"github.com/kuronosu/tela/telatest"
	"github.com/kuronosu/tela/web"
)

var _ = web.QueryResult[int]{} == web.QueryResult[int]{}
var _ = web.MutationResult[[]int, int]{} == web.MutationResult[[]int, int]{}

type filter struct{ Folder string }
type todo struct{ Folder, Title string }

var (
	listTodos = web.Query[filter, []string]("todos.list")
	addTodo   = web.Mutation[todo, string]("todos.add")
)

// store is a server's data for the fakes of one app.
type store struct {
	mu     sync.Mutex
	todos  []todo
	reads  atomic.Int32
	failed error         // of the next reads
	hold   chan struct{} // adding waits for it
	refuse error
	shown  chan struct{} // each read waits for one (saw)
}

func (s *store) list(ctx context.Context, f filter) ([]string, error) {
	s.reads.Add(1)
	if s.shown != nil {
		select {
		case <-s.shown:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed != nil {
		return nil, s.failed
	}
	out := []string{}
	for _, t := range s.todos {
		if t.Folder == f.Folder {
			out = append(out, t.Title)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { // two at once arrive in any order
		return strings.Compare(strings.TrimLeft(a, "abcdefghijklmnopqrstuvwxyz"), strings.TrimLeft(b, "abcdefghijklmnopqrstuvwxyz"))
	})
	return out, nil
}

func (s *store) add(ctx context.Context, t todo) (string, error) {
	if s.hold != nil {
		<-s.hold
	}
	if s.refuse != nil {
		return "", s.refuse
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.todos = append(s.todos, t)
	return fmt.Sprintf("%d todos", len(s.todos)), nil
}

func (s *store) set(titles ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.todos = nil
	for _, t := range titles {
		s.todos = append(s.todos, todo{"", t})
	}
}

func (s *store) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failed = err
}

// saw is told each build of a store with shown, so that an answer comes after
// the build that says it is asked for. One that is there before that build is
// shown in it, which is as it should be, and what the user sees depends then on
// how busy the machine is.
func (s *store) saw(q web.QueryResult[[]string]) {
	if q.IsFetching {
		select {
		case s.shown <- struct{}{}:
		default:
		}
	}
}

func (s *store) mount(t *testing.T, root func() tela.Node, opts ...telatest.Option) *telatest.App {
	t.Helper()
	return telatest.Mount(t, web.WithFakes(tela.C(root), listTodos.Fake(s.list), addTodo.Fake(s.add)), opts...)
}

// expectReads checks that the store was read n times. The screen may have the
// answer of one query before another asked with it reaches the store: it waits
// for the reads that are missing.
func (s *store) expectReads(t *testing.T, n int32) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); s.reads.Load() < n && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if got := s.reads.Load(); got != n {
		t.Errorf("%d reads, want %d", got, n)
	}
}

// show is the state of a query as text.
func show(q web.QueryResult[[]string]) string {
	s := strings.Join(q.Data, " ")
	for _, f := range []struct {
		on   bool
		name string
	}{{q.IsPending, "pending"}, {q.IsFetching, "fetching"}, {q.IsPlaceholder, "placeholder"}, {q.Err != nil, fmt.Sprintf("error:%v", q.Err)}} {
		if f.on {
			s += "[" + f.name + "]"
		}
	}
	return "<" + s + ">"
}

func TestUseQuery(t *testing.T) {
	t.Parallel()
	s := &store{shown: make(chan struct{}, 1)}
	s.set("milk", "bread")
	var builds []string
	view := func() tela.Node {
		q := web.UseQuery(listTodos, filter{})
		builds = append(builds, show(q))
		s.saw(q)
		return Div(Text(show(q)), Button(OnClick(q.Refetch), Text("Refetch")))
	}
	app := s.mount(t, view)
	app.ExpectText("<milk bread>")
	if want := []string{"<[pending][fetching]>", "<milk bread>"}; !slices.Equal(builds, want) {
		t.Errorf("the builds are %q, want %q", builds, want)
	}
	app.ExpectIdle()

	// An error keeps the data, and the next answer clears it.
	builds = nil
	s.fail(web.Errorf(web.Unavailable, "down"))
	app.Click(telatest.ByRole("button", "Refetch"))
	app.ExpectText("<milk bread[error:down]>")
	s.fail(nil)
	s.set("eggs")
	app.Click(telatest.ByRole("button", "Refetch"))
	app.ExpectText("<eggs>")
	want := []string{"<milk bread[fetching]>", "<milk bread[error:down]>", "<milk bread[fetching][error:down]>", "<eggs>"}
	if !slices.Equal(builds, want) {
		t.Errorf("the builds are %q, want %q", builds, want)
	}
	s.expectReads(t, 3)
}

func TestQueryThatFailsFirst(t *testing.T) {
	t.Parallel()
	s := &store{failed: web.NotFound}
	app := s.mount(t, func() tela.Node { return Text(show(web.UseQuery(listTodos, filter{}))) })
	app.ExpectText("<[error:not found]>")
	s.expectReads(t, 1)
}

// Components that ask the same share the answer and the call; one that mounts
// later shows what is known at once.
func TestQueryIsShared(t *testing.T) {
	t.Parallel()
	s := &store{}
	s.set("milk")
	var late []string
	item := func() tela.Node {
		return Div(Text(show(web.UseQuery(listTodos, filter{}, web.StaleTime(time.Minute)))))
	}
	lateItem := func() tela.Node {
		q := web.UseQuery(listTodos, filter{}, web.StaleTime(time.Minute))
		late = append(late, show(q))
		return Div(Text(show(q)))
	}
	app := s.mount(t, func() tela.Node {
		open, setOpen := tela.UseState(false)
		return Div(tela.C(item), tela.C(item), Button(OnClick(tela.Toggle(setOpen)), Text("Toggle")),
			If(open, tela.C(lateItem)))
	})
	app.ExpectCount(telatest.ByText("<milk>"), 2)
	toggle := func() { app.Click(telatest.ByRole("button", "Toggle")) }
	toggle()
	app.ExpectCount(telatest.ByText("<milk>"), 3)
	if !slices.Equal(late, []string{"<milk>"}) {
		t.Errorf("the late one built %q", late)
	}
	s.expectReads(t, 1)

	// Past the stale time, mounting asks again behind what is shown.
	toggle()
	app.Advance(2 * time.Minute)
	late = nil
	s.set("eggs")
	toggle()
	app.ExpectCount(telatest.ByText("<eggs>"), 3)
	if !slices.Equal(late, []string{"<milk[fetching]>", "<eggs>"}) {
		t.Errorf("the late one built %q", late)
	}
	s.expectReads(t, 2)
}

// An answer that nothing shows is kept for five minutes.
func TestQueryIsForgotten(t *testing.T) {
	t.Parallel()
	s := &store{}
	s.set("milk")
	var first string
	page := func() tela.Node {
		tela.UseOnce(func() bool { first = ""; return true })
		q := web.UseQuery(listTodos, filter{})
		if first == "" {
			first = show(q)
		}
		return Text(show(q))
	}
	app := s.mount(t, func() tela.Node {
		open, setOpen := tela.UseState(true)
		web.UseQuery(listTodos, filter{fmt.Sprint(open)}) // something new to keep
		return Div(Button(OnClick(tela.Toggle(setOpen)), Text("Toggle")), If(open, tela.C(page)))
	})
	toggle := func() { app.Click(telatest.ByRole("button", "Toggle")) }
	toggle()
	app.Advance(4 * time.Minute)
	toggle()
	if first != "<milk[fetching]>" {
		t.Errorf("after 4 minutes it starts as %s", first)
	}
	toggle()
	app.Advance(20 * time.Minute)
	toggle()
	toggle()
	app.Advance(20 * time.Minute)
	toggle()
	if first != "<[pending][fetching]>" {
		t.Errorf("after 20 minutes it starts as %s", first)
	}
}

func TestQueryRequestChanges(t *testing.T) {
	t.Parallel()
	for _, keep := range []bool{false, true} {
		t.Run(fmt.Sprint("keep ", keep), func(t *testing.T) {
			t.Parallel()
			s := &store{todos: []todo{{"a", "one"}, {"b", "two"}}}
			var builds []string
			app := s.mount(t, func() tela.Node {
				folder, setFolder := tela.UseState("a")
				opts := []web.QueryOption{web.StaleTime(time.Hour)}
				if keep {
					opts = append(opts, web.KeepPreviousData())
				}
				q := web.UseQuery(listTodos, filter{folder}, opts...)
				builds = append(builds, show(q))
				return Div(Text(show(q)), Button(OnClick(func() { setFolder.Set("b") }), Text("b")), Button(OnClick(func() { setFolder.Set("a") }), Text("a")))
			})
			app.ExpectText("<one>")
			builds = nil
			app.Click(telatest.ByRole("button", "b"))
			app.ExpectText("<two>")
			want := []string{"<[pending][fetching]>", "<two>"}
			if keep {
				want[0] = "<one[fetching][placeholder]>"
			}
			if !slices.Equal(builds, want) {
				t.Errorf("the builds are %q, want %q", builds, want)
			}
			builds = nil
			app.Click(telatest.ByRole("button", "a"))
			if want := []string{"<one>"}; !slices.Equal(builds, want) {
				t.Errorf("back: the builds are %q, want %q", builds, want)
			}
			s.expectReads(t, 2)
		})
	}
}

func TestQueryEnabledAndInterval(t *testing.T) {
	t.Parallel()
	s := &store{}
	s.set("milk")
	app := s.mount(t, func() tela.Node {
		on, setOn := tela.UseState(false)
		q := web.UseQuery(listTodos, filter{}, web.Enabled(on), web.RefetchInterval(time.Minute))
		return Div(Text(show(q)), Button(OnClick(tela.Toggle(setOn)), Text("Toggle")))
	})
	app.ExpectText("<[pending]>")
	app.Advance(5 * time.Minute)
	s.expectReads(t, 0)
	app.Click(telatest.ByRole("button", "Toggle"))
	app.ExpectText("<milk>")
	s.expectReads(t, 1)
	s.set("eggs")
	app.Advance(61 * time.Second)
	app.ExpectText("<eggs>")
	s.expectReads(t, 2)
	app.Click(telatest.ByRole("button", "Toggle"))
	app.Advance(5 * time.Minute)
	s.expectReads(t, 2)
}

// Nothing is asked every so often for a window that nobody sees (a tab that is
// not shown, a minimized window), and what it missed is asked for once, as soon
// as it is seen again.
func TestQueryIntervalWhileNotSeen(t *testing.T) {
	t.Parallel()
	for name, away := range map[string]func(w *headless.Window, on bool){
		"another tab": (*headless.Window).Suspend,
		"minimized": func(w *headless.Window, on bool) {
			if w.Minimize(); !on {
				w.SetMaximized(false)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := &store{}
			s.set("milk")
			b, host, win := rawwin.Mount(t, web.WithFakes(tela.C(func() tela.Node {
				return Text(show(web.UseQuery(listTodos, filter{}, web.StaleTime(time.Hour), web.RefetchInterval(time.Minute))))
			}), listTodos.Fake(s.list)), 300, 200, 1, core.Config{})
			expect := func(reads int32) {
				t.Helper()
				// The answers come from goroutines.
				for end, more := time.Now().Add(5*time.Second), 20; more > 0 && time.Now().Before(end); {
					if time.Sleep(time.Millisecond); s.reads.Load() >= reads {
						more--
					}
					rawwin.Settle(b, host)
				}
				s.expectReads(t, reads)
			}
			expect(1)
			rawwin.Hold(b, host, 61*time.Second)
			expect(2)
			away(win, true)
			for range 5 {
				rawwin.Hold(b, host, time.Minute)
				expect(2)
			}
			away(win, false)
			expect(3)
			away(win, true)
			rawwin.Hold(b, host, time.Second)
			away(win, false)
			expect(3) // it missed nothing
			rawwin.Hold(b, host, time.Minute)
			expect(4)
		})
	}
}

// Coming back to the window asks again for what is not up to date.
func TestQueryOnFocus(t *testing.T) {
	t.Parallel()
	s := &store{}
	s.set("milk")
	app := telatest.MountApp(t, tela.App{Title: "Main", Width: 300, Height: 200, Root: web.WithFakes(tela.C(func() tela.Node {
		return Div(tela.C(func() tela.Node { return Text(show(web.UseQuery(listTodos, filter{}))) }),
			tela.C(func() tela.Node { return Text(show(web.UseQuery(listTodos, filter{"hour"}, web.StaleTime(time.Hour)))) }),
			tela.Window{Title: "Other", Width: 100, Height: 100, Root: tela.C(func() tela.Node { return Text("other") })})
	}), listTodos.Fake(s.list))})
	app.ExpectText("<milk>")
	n := s.reads.Load()
	other := app.Window("Other")
	app.BringToFront()
	app.ExpectText("<milk>")
	other.BringToFront()
	s.set("eggs")
	before := s.reads.Load()
	app.BringToFront()
	app.ExpectText("<eggs>")
	if got := s.reads.Load(); got != before+1 || n > 3 {
		t.Errorf("%d reads at first, %d before the focus and %d after", n, before, got)
	}
}

// So does the network that comes back, with what failed without it.
func TestQueryOnline(t *testing.T) {
	t.Parallel()
	s := &store{}
	s.set("milk")
	app := s.mount(t, func() tela.Node { return Text(show(web.UseQuery(listTodos, filter{}, web.StaleTime(time.Hour)))) })
	app.ExpectText("<milk>")
	n := s.reads.Load()
	app.SetOnline(false)
	app.SetOnline(true)
	if got := s.reads.Load(); got != n {
		t.Errorf("%d reads, %d before: what is up to date is asked for again", got, n)
	}
	app = s.mount(t, func() tela.Node { return Text(show(web.UseQuery(listTodos, filter{}))) })
	app.ExpectText("<milk>")
	app.SetOnline(false)
	s.set("eggs")
	app.ExpectText("<milk>")
	app.SetOnline(true)
	app.ExpectText("<eggs>")
}

func TestInvalidate(t *testing.T) {
	t.Parallel()
	s := &store{}
	s.set("milk")
	app := s.mount(t, func() tela.Node {
		return Div(Text(show(web.UseQuery(listTodos, filter{}, web.StaleTime(time.Hour)))),
			Button(OnClick(listTodos.Invalidate), Text("Here")),
			Button(OnClick(func() {}), Text("Nothing")),
			tela.C(func() tela.Node {
				n, setN := tela.UseState(0)
				tela.UseGo(func(ctx context.Context) {
					if n > 0 {
						listTodos.Invalidate() // as an event of a stream would
					}
				}, n)
				return Button(OnClick(func() { setN.Set(n + 1) }), Text("Elsewhere"))
			}))
	})
	app.ExpectText("<milk>")
	s.set("eggs")
	app.Click(telatest.ByRole("button", "Here"))
	app.ExpectText("<eggs>")
	s.set("bread")
	app.Click(telatest.ByRole("button", "Elsewhere"))
	app.ExpectText("<bread>")
	s.expectReads(t, 3)
}

// The page may have the answer of a list that the program does not show at
// first, such as one in a panel this user keeps closed: a change makes it old.
func TestInvalidateTheAnswersOfThePage(t *testing.T) {
	for _, opt := range []web.MutationOption{web.Invalidates(pageList), web.Resets(pageList), web.Resets()} {
		pageMu.Lock()
		pageItems = []string{"milk"}
		pageMu.Unlock()
		open := true
		app := tela.App{Title: "Lists", Root: tela.C(func() tela.Node {
			shown, setShown := tela.UseState(open)
			add := web.UseMutation(pageAdd, opt)
			return Div(Button(OnClick(func() { add.Mutate("eggs") }), Text("Add")),
				Button(OnClick(tela.Toggle(setShown)), Text("Toggle")),
				If(shown, tela.C(func() tela.Node { return Text(show(web.UseQuery(pageList, web.None{}))) })))
		})}
		page := telatest.OpenPage(t, web.Handler(web.Pages(app)), "/")
		page.ExpectText("<milk>")
		for _, change := range []bool{false, true} {
			open = false
			a := page.Start(app)
			want := "<milk>"
			if change {
				a.Click(telatest.ByRole("button", "Add"))
				want = "<milk eggs>"
			}
			a.Click(telatest.ByRole("button", "Toggle"))
			a.ExpectText(want)
		}
	}
}

var (
	pageList  = web.Query[web.None, []string]("test.pagelist")
	pageAdd   = web.Mutation[string, web.None]("test.pageadd")
	pageMu    sync.Mutex
	pageItems []string
)

func init() {
	pageList.Handle(func(context.Context, web.None) ([]string, error) {
		pageMu.Lock()
		defer pageMu.Unlock()
		return slices.Clone(pageItems), nil
	})
	pageAdd.Handle(func(_ context.Context, s string) (web.None, error) {
		pageMu.Lock()
		defer pageMu.Unlock()
		pageItems = append(pageItems, s)
		return web.None{}, nil
	})
}

// Resets forgets what the last user saw at once; Invalidates shows it until the
// answer comes. Neither asks for a query that is not Enabled.
func TestResets(t *testing.T) {
	t.Parallel()
	for _, reset := range []bool{true, false} {
		s, off := &store{shown: make(chan struct{}, 1)}, atomic.Int32{}
		s.set("mine")
		var builds []string
		app := telatest.Mount(t, web.WithFakes(tela.C(func() tela.Node {
			opt := web.Invalidates(listTodos, countReads)
			if reset {
				opt = web.Resets()
			}
			add := web.UseMutation(addTodo, opt)
			q := web.UseQuery(listTodos, filter{}, web.StaleTime(time.Hour), web.KeepPreviousData())
			web.UseQuery(countReads, web.None{}, web.Enabled(false))
			builds = append(builds, show(q))
			s.saw(q)
			return Div(Text(show(q)), Button(OnClick(func() { add.Mutate(todo{"", "x"}) }), Text("Change")))
		}), listTodos.Fake(s.list), addTodo.Fake(func(context.Context, todo) (string, error) {
			if s.refuse != nil {
				return "", s.refuse
			}
			s.set("theirs")
			return "", nil
		}), countReads.Fake(func(context.Context, web.None) (int, error) { return int(off.Add(1)), nil })))
		app.ExpectText("<mine>")

		s.refuse = web.Forbidden
		app.Click(telatest.ByRole("button", "Change"))
		app.ExpectText("<mine>")
		if slices.Contains(builds[2:], "<[pending][fetching]>") {
			t.Errorf("a mutation that failed resets: %q", builds)
		}
		s.refuse, builds = nil, nil
		app.Click(telatest.ByRole("button", "Change"))
		app.ExpectText("<theirs>")
		if pending := slices.Contains(builds, "<[pending][fetching]>"); pending != reset {
			t.Errorf("reset %v: the builds are %q", reset, builds)
		}
		if reset && slices.ContainsFunc(builds[1:], func(s string) bool { return strings.Contains(s, "mine") && !strings.Contains(s, "fetching") }) {
			t.Errorf("the answer of before is shown after the reset: %q", builds)
		}
		if n := off.Load(); n != 0 {
			t.Errorf("a query that is not enabled was asked for %d times", n)
		}
	}
}

var countReads = web.Query[web.None, int]("todos.count")

func todoForm(opts func() []web.MutationOption, results *[]string) func() tela.Node {
	return func() tela.Node {
		q := web.UseQuery(listTodos, filter{}, web.StaleTime(time.Hour))
		other := web.UseQuery(listTodos, filter{"other"}, web.StaleTime(time.Hour))
		add := web.UseMutation(addTodo, opts()...)
		state := "data:" + add.Data
		if add.Err != nil {
			state += " error:" + add.Err.Error()
		}
		if add.IsPending {
			state += " pending"
		}
		return Div(Text(show(q)), Text("other"+show(other)), Text("("+state+")"),
			Button(OnClick(func() {
				add.Mutate(todo{"", fmt.Sprint("new", len(q.Data))}, func(r string, err error) {
					*results = append(*results, fmt.Sprint(r, " ", err))
				})
			}), Text("Add")),
			Button(OnClick(add.Reset), Text("Reset")))
	}
}

func TestUseMutation(t *testing.T) {
	t.Parallel()
	s := &store{}
	s.set("milk")
	var results []string
	app := s.mount(t, todoForm(func() []web.MutationOption { return []web.MutationOption{web.Invalidates(listTodos)} }, &results))
	app.ExpectText("<milk>")
	app.ExpectText("(data:)")
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectText("(data:2 todos)")
	app.ExpectText("<milk new1>")

	s.refuse = web.Errorf(web.Forbidden, "not yours")
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectText("(data:2 todos error:not yours)")
	app.Click(telatest.ByRole("button", "Reset"))
	app.ExpectText("(data:)")
	if want := []string{"2 todos <nil>", " not yours"}; !slices.Equal(results, want) {
		t.Errorf("the results are %q", results)
	}
	s.expectReads(t, 2+2+2) // both lists: at first, and after each mutation
}

func optimisticAdd() []web.MutationOption {
	return []web.MutationOption{web.Optimistic(listTodos, func(old []string, f filter, n todo) []string {
		if f.Folder != n.Folder {
			return old
		}
		return append(slices.Clone(old), n.Title+"?")
	})}
}

func TestOptimistic(t *testing.T) {
	t.Parallel()
	s := &store{hold: make(chan struct{})}
	s.set("milk")
	var results []string
	app := s.mount(t, todoForm(optimisticAdd, &results), telatest.NoSettle())
	app.ExpectText("<milk>")
	app.ExpectText("other<>") // a mutation stops the reads on their way, which start again

	add := func() { // without waiting for the server's answer
		app.Focus(telatest.ByRole("button", "Add"))
		app.Press("Enter")
	}
	add()
	app.ExpectText("<milk new1?>")
	app.ExpectText("other<>")
	add()
	app.ExpectText("<milk new1? new2?>")
	s.expectReads(t, 2)

	// The first one ends, and the second still shows; the answer waits for it.
	s.hold <- struct{}{}
	app.ExpectText("<milk new1? new2?>")
	s.expectReads(t, 2)
	s.hold <- struct{}{}
	app.ExpectText("<milk new1 new2>")
	s.expectReads(t, 4)

	// A failure takes back its own change only.
	add()
	app.ExpectText("<milk new1 new2 new3?>")
	s.refuse = errors.New("no")
	s.hold <- struct{}{}
	app.ExpectText("<milk new1 new2>")
	close(s.hold)
	s.expectReads(t, 6)
}

// The change stays after the mutation until the server's answer has it, even if
// the answer fails.
func TestOptimisticWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	s := &store{}
	s.set("milk")
	var results []string
	app := s.mount(t, todoForm(optimisticAdd, &results))
	app.ExpectText("<milk>")
	s.fail(web.Unavailable)
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectText("<milk new1?[error:the server cannot be reached; try again]>")
	s.fail(nil)
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectText("<milk new1 new2>")
}

// A mutation goes on without its component, and tells it nothing; only OnSettled
// is called all the same.
func TestMutationOutlivesItsComponent(t *testing.T) {
	t.Parallel()
	s := &store{hold: make(chan struct{})}
	called, settled := false, []string(nil)
	form := func(leave func()) tela.Node {
		return tela.C(func() tela.Node {
			add := web.UseMutation(addTodo, web.Invalidates(listTodos),
				web.OnSettled(func(got string, err error, sent todo) {
					settled = append(settled, fmt.Sprint(got, err, sent))
				}))
			return Button(OnClick(func() {
				add.Mutate(todo{"", "milk"}, func(string, error) { called = true })
				leave()
			}), Text("Add"))
		})
	}
	app := s.mount(t, func() tela.Node {
		open, setOpen := tela.UseState(true)
		q := web.UseQuery(listTodos, filter{})
		return Div(Text(show(q)), If(open, form(func() { setOpen.Set(false) })))
	}, telatest.NoSettle())
	app.ExpectText("<>") // the button moves when the answer comes
	app.Click(telatest.ByRole("button", "Add"))
	app.ExpectCount(telatest.ByRole("button", "Add"), 0)
	close(s.hold)
	app.ExpectText("<milk>")
	if called {
		t.Error("done was called for a component that is gone")
	}
	if len(settled) != 1 || !strings.Contains(settled[0], "milk") || !strings.Contains(settled[0], "<nil>") {
		t.Errorf("OnSettled: %q", settled)
	}
}

func TestHookMistakes(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		f    func() tela.Node
		want string
	}{
		{func() tela.Node { web.UseQuery(web.QueryFunc[int, int](nil), 1); return nil }, "declared with web.Query"},
		{func() tela.Node { web.UseMutation(web.MutationFunc[int, int](nil)); return nil }, "declared with web.Mutation"},
		{func() tela.Node { web.UseStream(web.StreamFunc[int, int](nil), 1, nil); return nil }, "declared with web.Stream"},
		{func() tela.Node {
			web.UseMutation(addTodo, web.Optimistic(listTodos, func(old []string, _ filter, n int) []string { return old }))
			return nil
		}, "web.UseMutation(todos.add): the function of web.Optimistic takes a int, and the request of todos.add is a web_test.todo"},
		{func() tela.Node {
			web.UseMutation(addTodo, web.OnSettled(func(int, error, todo) {}))
			return nil
		}, "web.UseMutation(todos.add): the function of web.OnSettled takes a int, and the result of todos.add is a "},
	} {
		var msg string
		func() {
			defer func() { msg = fmt.Sprint(recover()) }()
			telatest.Mount(t, tela.C(c.f), telatest.AllowDev("panic"))
		}()
		if !strings.Contains(msg, c.want) {
			t.Errorf("%q does not say %q", msg, c.want)
		}
	}
	if msg := panics(func() { web.QueryResult[int]{}.Refetch() }); !strings.Contains(msg, "web.UseQuery") {
		t.Error(msg)
	}
	if msg := panics(func() { web.MutationResult[int, int]{}.Mutate(1) }); !strings.Contains(msg, "web.UseMutation") {
		t.Error(msg)
	}
}

// Each app has its own fakes, answers and cookies, also for the calls of a
// UseAsync, which have nothing but a context.
func TestAppsAreApart(t *testing.T) {
	for i := range 8 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			s := &store{}
			s.set(fmt.Sprint("mine", i))
			app := s.mount(t, func() tela.Node {
				a := tela.UseAsync(func(ctx context.Context) ([]string, error) { return listTodos(ctx, filter{}) }, tela.Once)
				b := web.UseQuery(listTodos, filter{})
				return Div(Text("async "+strings.Join(a.Data, "")), Text("query "+strings.Join(b.Data, "")), tela.C(signInForm))
			})
			app.ExpectText(fmt.Sprint("async mine", i))
			app.ExpectText(fmt.Sprint("query mine", i))
			app.ExpectText("who: nobody")
			if i%2 == 0 {
				app.Click(telatest.ByRole("button", "Sign in"))
				app.ExpectText("who: Ana")
				app.Click(telatest.ByRole("button", "Sign out"))
				app.ExpectText("who: nobody")
			}
		})
	}
}

type user struct{ Name string }

var (
	sessions = web.Sessions[user]{Keys: []string{strings.Repeat("k", 32)}}
	whoAmI   = web.Query[web.None, string]("session.who")
	signIn   = web.Mutation[string, web.None]("session.signin")
	signOut  = web.Mutation[web.None, web.None]("session.signout")
	setPlain = web.Mutation[string, string]("session.cookie")
)

func init() {
	whoAmI.Handle(func(ctx context.Context, _ web.None) (string, error) {
		if u, ok := sessions.Get(ctx); ok {
			return u.Name, nil
		}
		return "nobody", nil
	})
	signIn.Handle(func(ctx context.Context, name string) (web.None, error) {
		err := sessions.Set(ctx, user{name})
		if u, ok := sessions.Get(ctx); err == nil && (!ok || u.Name != name) {
			return web.None{}, errors.New("the call does not see its own session")
		}
		return web.None{}, err
	})
	signOut.Handle(func(ctx context.Context, _ web.None) (web.None, error) { return web.None{}, sessions.Clear(ctx) })
	setPlain.Handle(func(ctx context.Context, v string) (string, error) {
		old := ""
		if c, err := web.Request(ctx).Cookie("plain"); err == nil {
			old = c.Value
		}
		return old, web.SetCookie(ctx, &http.Cookie{Name: "plain", Value: v, Path: "/"})
	})
}

func signInForm() tela.Node {
	who := web.UseQuery(whoAmI, web.None{})
	in, out := web.UseMutation(signIn, web.Invalidates(whoAmI)), web.UseMutation(signOut, web.Invalidates(whoAmI))
	return Div(Text("who: "+who.Data),
		Button(OnClick(func() { in.Mutate("Ana") }), Text("Sign in")),
		Button(OnClick(func() { out.Mutate(web.None{}) }), Text("Sign out")))
}

// A component listens to a stream while it is mounted; one that stays open does
// not keep the app from settling.
func TestStreamInAComponent(t *testing.T) {
	listener := func() tela.Node {
		n, setN := tela.UseState(0)
		tela.UseGo(func(ctx context.Context) {
			for _, err := range countTo(ctx, ask{"waits", 3}, web.Reconnect(nil)) {
				if err == nil {
					setN.Update(func(n int) int { return n + 1 })
				}
			}
		}, tela.Once)
		return Textf("%d events", n)
	}
	app := telatest.MountFunc(t, func() tela.Node {
		open, setOpen := tela.UseState(true)
		return Div(If(open, tela.C(listener)), Button(OnClick(tela.Toggle(setOpen)), Text("Toggle")))
	})
	app.ExpectText("3 events")
	app.ExpectIdle()
	before := left.Load()
	app.Click(telatest.ByRole("button", "Toggle"))
	for range 200 {
		if left.Load() > before {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Error("the handler goes on without its listener")
}
