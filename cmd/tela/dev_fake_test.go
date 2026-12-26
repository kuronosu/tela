package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/devloop"
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/remote"
)

// The fake children of the supervisor's tests are this test binary,
// re-executed with envFake set to a mode: TestMain runs fakeChild instead of
// the tests. A fake child speaks the remote protocol and the devloop kinds
// directly (the role of the teladev runtime, task T3), so the supervisor is
// tested without a real Tela app.
//
// It shows one solid color: R is its build generation, G its counter (its
// state: kept across reloads), B the clicks this process received itself,
// plus 0x80 when it sees the system in dark mode. A primary press
// increments the counter; the key "p" makes it panic; a close request
// closes the window and quits (exit 0).
//
// Modes: "ok"; "slow" (the first frame waits fakeSlow); "slowstart" (it
// waits fakeSlow before it connects, as a scanned executable starts late);
// "noframe" (never
// presents); "crash" (exits with status 3 before connecting its window);
// "panic" (reports a panic and exits with status 2 at startup); "nosave"
// (no state.save handler); "noquit" (stays when it is asked to quit, or loses its host); "late" (the state report comes 150 ms after
// start), "noreport" (none) and "lines" (the report has fakeReportLines,
// for -v); "stdio" checks that its standard output
// and error are pipes and writes fakeLines numbered lines to each;
// "nullout" checks that its standard output is not a pipe (the null
// device); "orphan" starts a process ("hold", fakeHolder) that inherits
// its standard output and error and outlives it. The key "g" panics in
// another goroutine. "tools" also answers the DevTools kinds
// (fakeDevTools) and tells the test what it receives: fake.instrument (the
// state), fake.key (each key press, "Key|Text"), fake.release (each key
// release, "Key"), fake.up (each pointer release, its button), fake.focus
// and fake.highlight (the element). "toolslate" is "tools" in a child that
// asks to start instrumented (devloop.KindToolsStart) and starts with the
// instrumentation off whatever the answer, as a child whose answer came
// too late does.
//
// One mode is no child of tela dev: "sign" is a -sign-cmd for tela
// package's tests that runs on every system (a shell script does not run
// on Windows): it writes "signed\n" to the file named by its last argument
// plus ".sig", as gpg --detach-sign writes a signature next to the file.
const envFake = "TELA_DEV_TEST_FAKE"

const (
	fakeSlow  = 400 * time.Millisecond
	fakeLines = 500
)

// fakeReportLines are the lines of the "lines" mode's state report.
var fakeReportLines = []string{
	"Toggle's UseRef #3 (aria.useBoolState) resets: holds an aria.boolState with the unexported field cur (x2)",
	"Counter's UseRef #2 resets: holds a func()",
}

// envFakeGo makes this test binary a go command (fakeGo) that runs the real
// one, named by the variable, except that the GOFLAGS of go env -json is
// the contents of fakeGoFlagsFile in its working directory (a GOFLAGS that
// depends on the directory, as a go.env of the toolchain a module selects
// can), or nothing. Each go env appends its working directory to the file
// named by envFakeGoLog, if set.
const (
	envFakeGo    = "TELA_DEV_TEST_FAKEGO"
	envFakeGoLog = "TELA_DEV_TEST_FAKEGO_LOG"
)

const fakeGoFlagsFile = "fake-goflags"

func TestMain(m *testing.M) {
	if goBin, ok := os.LookupEnv(envFakeGo); ok {
		os.Exit(fakeGo(goBin, os.Args[1:]))
	}
	if mode, ok := os.LookupEnv(envFake); ok {
		os.Exit(fakeChild(mode))
	}
	serveTests(m)
}

func fakeGo(goBin string, args []string) int {
	if len(args) > 2 && args[0] == "env" && args[1] == "-json" {
		if os.Getenv("CGO_ENABLED") != "0" {
			fmt.Fprintln(os.Stderr, "fake go: go env runs without the builds' CGO_ENABLED=0")
			return 1
		}
		if log := os.Getenv(envFakeGoLog); log != "" {
			wd, _ := os.Getwd()
			f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if err != nil {
				fmt.Fprintln(os.Stderr, "fake go:", err)
				return 1
			}
			fmt.Fprintln(f, wd)
			f.Close()
		}
		out, err := exec.Command(goBin, args...).Output()
		var v map[string]string
		if err == nil {
			err = json.Unmarshal(out, &v)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "fake go:", err)
			return 1
		}
		data, _ := os.ReadFile(fakeGoFlagsFile)
		v["GOFLAGS"] = strings.TrimSpace(string(data))
		out, _ = json.Marshal(v)
		fmt.Printf("%s\n", out)
		return 0
	}
	cmd := exec.Command(goBin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "fake go:", err)
		return 1
	}
	return 0
}

func fakeChild(mode string) int {
	switch mode {
	case "hold":
		return fakeHolder()
	case "sign":
		if len(os.Args) < 2 {
			fmt.Fprintln(os.Stderr, "fake sign: no file to sign")
			return 1
		}
		if err := os.WriteFile(os.Args[len(os.Args)-1]+".sig", []byte("signed\n"), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "fake sign:", err)
			return 1
		}
		return 0
	}
	if mode == "slowstart" {
		time.Sleep(fakeSlow)
	}
	b, err := remote.DialEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake:", err)
		return 4
	}
	gen, _ := strconv.Atoi(os.Getenv(remote.EnvTag))
	noState := os.Getenv(devloop.EnvNoState) == "1"
	if os.Getenv(devloop.EnvChild) != "1" {
		b.Notify("fake.error", []byte(devloop.EnvChild+" is not set"))
	}
	if os.Getenv("TELA_DEV") != "1" && os.Getenv("FAKE_EXPECT_DEV") != "" {
		b.Notify("fake.error", []byte("TELA_DEV is not 1"))
	}
	count := 0
	if !noState {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		data, err := b.Request(ctx, devloop.KindStateLoad, nil)
		cancel()
		if err != nil {
			b.Notify("fake.error", []byte("state.load: "+err.Error()))
		} else if len(data) > 0 {
			count, _ = strconv.Atoi(string(data))
			report := devloop.StateReport{Kept: 1, Reset: 2}.Encode()
			if mode == "lines" {
				// The lines for -v, on the wire: a length and the bytes each.
				for _, l := range fakeReportLines {
					report = binary.AppendUvarint(report, uint64(len(l)))
					report = append(report, l...)
				}
			}
			switch mode {
			case "late":
				// Like the real runtime: once the state is restored, a
				// few frames after the first one.
				time.AfterFunc(150*time.Millisecond, func() { b.Notify(devloop.KindStateReport, report) })
			case "noreport":
			default:
				b.Notify(devloop.KindStateReport, report)
			}
		}
	}
	switch mode {
	case "crash":
		return 3
	case "panic":
		b.Notify(devloop.KindPanic, devloop.PanicPayload("startup boom", debug.Stack()))
		fmt.Fprintln(os.Stderr, "panic: startup boom")
		return 2
	}
	if mode == "orphan" {
		exe, err := os.Executable()
		if err == nil {
			cmd := exec.Command(exe, "-test.run=^$")
			cmd.Env = append(os.Environ(), envFake+"=hold") // the last value wins
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			err = cmd.Start() // not waited for: it outlives this process
		}
		if err != nil {
			b.Notify("fake.error", []byte("orphan: "+err.Error()))
		}
	}
	if mode == "nullout" {
		if fi, err := os.Stdout.Stat(); err != nil || fi.Mode()&os.ModeNamedPipe != 0 {
			b.Notify("fake.error", []byte(fmt.Sprintf("stdout is a pipe nobody needs (%v)", err)))
		}
	}
	if mode == "stdio" {
		// The supervisor forwards its children's output: they never write
		// to the terminal themselves (ADR-119).
		for _, f := range []*os.File{os.Stdout, os.Stderr} {
			if fi, err := f.Stat(); err != nil || fi.Mode()&os.ModeNamedPipe == 0 {
				b.Notify("fake.error", []byte(fmt.Sprintf("%s is not a pipe (%v)", f.Name(), err)))
			}
		}
		for i := range fakeLines {
			fmt.Fprintf(os.Stdout, "out %d\n", i)
			fmt.Fprintf(os.Stderr, "err %d\n", i)
		}
	}
	if mode != "nosave" {
		b.Handle(devloop.KindStateSave, func([]byte) ([]byte, error) {
			if noState {
				b.Notify("fake.error", []byte("state.save under --no-state"))
			}
			return []byte(strconv.Itoa(count)), nil
		})
	}
	b.Handle(devloop.KindQuit, func([]byte) ([]byte, error) {
		if mode != "noquit" {
			b.Quit()
		}
		return nil, nil
	})
	w, err := b.NewWindow(platform.WindowOptions{Title: "fake " + strconv.Itoa(gen), Size: platform.Size{W: 100, H: 80}})
	if err != nil {
		fmt.Fprintln(os.Stderr, "fake:", err)
		return 4
	}
	clicks := 0
	picking := false
	if mode == "toolslate" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, err := b.Request(ctx, devloop.KindToolsStart, nil) // the answer is ignored: it came too late
		cancel()
		if err != nil {
			b.Notify("fake.error", []byte("tools.start: "+err.Error()))
		}
		mode = "tools"
	}
	if mode == "tools" {
		fakeDevTools(b, gen, &picking)
	}
	dark := b.Settings().DarkMode
	dirty, first := true, true
	var fb *image.RGBA
	err = b.Run(platform.HandlerFunc(func(_ platform.Window, e platform.Event) {
		switch e := e.(type) {
		case platform.ConfigureEvent:
			dirty = true
		case platform.SettingsEvent:
			dark = e.Settings.DarkMode
			dirty = true
			w.RequestFrame()
		case platform.PointerEvent:
			if picking && e.Action == platform.PointerDown {
				picking = false
				b.Notify(devloop.KindToolsPicked, []byte(`{"window":1,"id":7}`))
				return
			}
			if e.Action == platform.PointerUp && mode == "tools" {
				b.Notify("fake.up", []byte(strconv.Itoa(int(e.Button))))
			}
			if e.Action == platform.PointerDown && e.Button == platform.ButtonPrimary {
				count++
				clicks++
				dirty = true
				w.RequestFrame()
			}
		case platform.FocusEvent:
			if mode == "tools" {
				b.Notify("fake.focus", []byte(strconv.FormatBool(e.Focused)))
			}
		case platform.KeyEvent:
			if mode == "tools" {
				if e.Action == platform.KeyPress {
					b.Notify("fake.key", []byte(string(e.Key)+"|"+e.Text))
				} else {
					b.Notify("fake.release", []byte(string(e.Key)))
				}
				return
			}
			if e.Action == platform.KeyPress && e.Key == "g" {
				// A panic in another goroutine: nobody can recover it, the
				// runtime prints it and exits with status 2.
				go func() { panic("goroutine boom") }()
			}
			if e.Action == platform.KeyPress && e.Key == "p" {
				b.Notify(devloop.KindPanic, devloop.PanicPayload("boom", debug.Stack()))
				fmt.Fprintln(os.Stderr, "panic: boom")
				os.Exit(2)
			}
		case platform.CloseRequestedEvent:
			w.Close()
			b.Quit()
		case platform.FrameEvent:
			if !dirty || mode == "noframe" {
				return
			}
			if first && mode == "slow" {
				time.Sleep(fakeSlow)
			}
			first, dirty = false, false
			p := w.Metrics().Physical()
			if fb == nil || fb.Rect.Max != p {
				fb = image.NewRGBA(image.Rectangle{Max: p})
			}
			c := color.RGBA{R: uint8(gen), G: uint8(count), B: uint8(clicks), A: 255}
			if dark {
				c.B |= 0x80
			}
			for i := 0; i < len(fb.Pix); i += 4 {
				fb.Pix[i], fb.Pix[i+1], fb.Pix[i+2], fb.Pix[i+3] = c.R, c.G, c.B, c.A
			}
			if err := w.Present(fb, nil); err != nil {
				b.Notify("fake.error", []byte(err.Error()))
			}
		}
	}))
	if err != nil {
		if mode == "noquit" {
			time.Sleep(2 * devWait) // only a kill ends it before a test gives up
		}
		return 1
	}
	return 0
}

// fakeDevTools answers the DevTools kinds as the child runtime would, with
// canned results: one element whose text names the window and build, a
// frame profile pushed when the instrumentation turns on, a log entry.
// The handlers run on the UI thread, like the event handler, which reads
// picking.
func fakeDevTools(b *remote.Backend, gen int, picking *bool) {
	on := false
	params := func(p []byte) devloop.ToolsParams {
		var q devloop.ToolsParams
		if err := json.Unmarshal(p, &q); err != nil {
			b.Notify("fake.error", []byte("tools params: "+err.Error()))
		}
		return q
	}
	reply := func(v any) ([]byte, error) { return json.Marshal(v) }
	b.Handle(devloop.KindToolsInstrument, func(p []byte) ([]byte, error) {
		on = params(p).On
		b.Notify("fake.instrument", []byte(strconv.FormatBool(on)))
		if on {
			b.Notify(devloop.KindToolsFrames, []byte(`{"window":1,"profiles":[{"frame":1,"built":1,"builtIDs":[1]}]}`))
		}
		return reply(map[string]bool{"on": on})
	})
	need := func(fn func(q devloop.ToolsParams) (any, error)) func([]byte) ([]byte, error) {
		return func(p []byte) ([]byte, error) {
			if !on {
				return nil, errors.New("the instrumentation is off")
			}
			v, err := fn(params(p))
			if err != nil {
				return nil, err
			}
			return reply(v)
		}
	}
	b.Handle(devloop.KindToolsElements, need(func(q devloop.ToolsParams) (any, error) {
		return map[string]any{"elements": []map[string]any{{"id": 1, "kind": "fake", "depth": 0, "text": fmt.Sprintf("window %d build %d", q.Window, gen)}}}, nil
	}))
	b.Handle(devloop.KindToolsElement, need(func(q devloop.ToolsParams) (any, error) {
		if q.ID != 1 {
			return nil, fmt.Errorf("no element %d", q.ID)
		}
		return map[string]any{"id": 1, "kind": "fake", "depth": 0, "recent": []map[string]any{{"frame": 1, "reasons": []map[string]any{{"cause": "state", "hook": 0}}}}}, nil
	}))
	b.Handle(devloop.KindToolsInspect, need(func(q devloop.ToolsParams) (any, error) {
		return map[string]any{"kind": "root"}, nil
	}))
	b.Handle(devloop.KindToolsSemantics, need(func(q devloop.ToolsParams) (any, error) {
		return map[string]any{"yaml": "- button \"Go\"\n", "nodes": []int{3}, "elements": []int{1}}, nil
	}))
	b.Handle(devloop.KindToolsProfiles, need(func(q devloop.ToolsParams) (any, error) {
		return map[string]any{"profiles": []map[string]any{{"frame": q.Since + 1}}}, nil
	}))
	b.Handle(devloop.KindToolsLogs, need(func(q devloop.ToolsParams) (any, error) {
		return map[string]any{"logs": []map[string]any{{"window": 1, "entries": []map[string]any{{"seq": 1, "at": time.Now(), "level": "WARN", "msg": "fake warning"}}}}}, nil
	}))
	b.Handle(devloop.KindToolsPick, need(func(q devloop.ToolsParams) (any, error) {
		*picking = q.On
		return struct{}{}, nil
	}))
	b.Handle(devloop.KindToolsHighlight, need(func(q devloop.ToolsParams) (any, error) {
		b.Notify("fake.highlight", []byte(strconv.FormatUint(q.ID, 10)))
		return struct{}{}, nil
	}))
}

// fakeHolder is the process an "orphan" child leaves running with its
// output: it writes a line every fakeTick until a write fails (the pipe was
// closed), for at most 10 s.
func fakeHolder() int {
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) {
		if _, err := fmt.Println("holder tick"); err != nil {
			return 0
		}
		time.Sleep(fakeTick)
	}
	return 0
}

const fakeTick = 50 * time.Millisecond

// fakeBuilder "builds" by returning the test binary in a fake mode.
type fakeBuilder struct {
	exe string

	mu        sync.Mutex
	modes     map[int]string        // generation -> mode (default "ok")
	fail      map[int]string        // generation -> compiler output of a failed build
	block     map[int]chan struct{} // generation -> released when closed
	cancelled []int
	builds    int
}

func (f *fakeBuilder) build(ctx context.Context, gen int) buildResult {
	f.mu.Lock()
	f.builds++
	mode := f.modes[gen]
	fail, failed := f.fail[gen]
	block := f.block[gen]
	f.mu.Unlock()
	res := buildResult{gen: gen, exe: f.exe, args: []string{"-test.run=^$"}, start: time.Now()}
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
			f.mu.Lock()
			f.cancelled = append(f.cancelled, gen)
			f.mu.Unlock()
			res.err, res.end = ctx.Err(), time.Now()
			return res
		}
	}
	if mode == "" {
		mode = "ok"
	}
	res.env = []string{envFake + "=" + mode}
	if failed {
		res.err, res.output = errors.New("exit status 1"), fail
	}
	res.end = time.Now()
	return res
}

func (f *fakeBuilder) set(gen int, mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modes[gen] = mode
}
