package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/devloop"
)

// fakePhone is a phone that runs the devloop.PhoneApp of the last build that
// was installed, and writes down what is asked of it.
type fakePhone struct {
	t     *testing.T
	hands bool // the user opens the app
	fails error
	slow  time.Duration // of an install

	mu     sync.Mutex
	did    []string
	packed devloop.Phone
	app    *devloop.PhoneApp
	conns  []net.Conn
	end    chan phoneEnd
}

func (f *fakePhone) note(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.did = append(f.did, fmt.Sprintf(format, args...))
}

func (f *fakePhone) name() string { return "a phone" }
func (f *fakePhone) opens() bool  { return !f.hands }
func (f *fakePhone) devPort() int { return 1234 }
func (f *fakePhone) close()       {}

func (f *fakePhone) pack(_ context.Context, _ string, opts buildOptions, _, _ string, stderr io.Writer) (phonePackage, error) {
	if f.fails != nil {
		fmt.Fprintln(stderr, "main.go:3: oops")
		return phonePackage{}, f.fails
	}
	var err error
	f.packed, err = devloop.ParsePhone(opts.dev)
	return phonePackage{id: "com.example.a", name: "A"}, err
}

func (f *fakePhone) install(context.Context, phonePackage) error {
	time.Sleep(f.slow)
	f.note("install %d", f.packed.Build)
	f.mu.Lock()
	defer f.mu.Unlock()
	seeded := f.packed.Build > 1 && !f.packed.Fresh
	f.app = devloop.NewPhoneApp(f.packed, seeded, func(done func(error)) {
		f.note("save")
		done(nil)
	})
	f.app.Quit = func() {
		f.note("quit")
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, c := range f.conns {
			c.Close()
		}
	}
	if seeded {
		f.app.SetReport(devloop.StateReport{Kept: 3, Reset: 1})
	}
	for _, c := range f.conns {
		c.Close()
	}
	f.conns, f.end = nil, make(chan phoneEnd, 1)
	return nil
}

func (f *fakePhone) follow(ctx context.Context, _ phonePackage, _ io.Writer) (phoneEnd, error) {
	select {
	case end := <-f.end:
		return end, nil
	case <-ctx.Done():
		f.note("stop")
		return phoneEnd{}, nil
	}
}

func (f *fakePhone) dial(context.Context, devloop.Phone) (net.Conn, error) {
	c, app := net.Pipe()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.conns = append(f.conns, app)
	go f.app.Serve(&oneConn{conn: app})
	return c, nil
}

// oneConn is a listener with one call.
type oneConn struct {
	net.Listener
	conn net.Conn
}

func (l *oneConn) Accept() (net.Conn, error) {
	c := l.conn
	if l.conn = nil; c == nil {
		return nil, net.ErrClosed
	}
	return c, nil
}

// lines is the terminal.
type lines struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(b)
}

// wait takes what was written once it has all the words.
func (l *lines) wait(t *testing.T, words ...string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		l.mu.Lock()
		s := l.text.String()
		all := !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(s, w) })
		if all {
			l.text.Reset()
		}
		l.mu.Unlock()
		if all {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("no %q in:\n%s", words, s)
		}
	}
}

func TestPhoneDev(t *testing.T) {
	wait := phoneCall
	phoneCall = time.Millisecond
	t.Cleanup(func() { phoneCall = wait })
	for _, hands := range []bool{false, true} {
		f, out := &fakePhone{t: t, hands: hands}, &lines{}
		ctx, quit := context.WithCancel(t.Context())
		d := &phoneDev{phone: f, log: &devLog{w: out}, stdout: out, tmp: t.TempDir(), ctx: ctx,
			app: devloop.Phone{Session: "ABCDEFGHIJKLMNOPQRSTUVWXYZ", Port: 1234}, changed: func([]listedPackage) {}}
		build := func(gen int, keep bool) {
			d.built(d.build(ctx, gen, time.Now(), keep), nil, time.Time{}, keep)
		}
		says := func(line string) string { // on an iPhone the time is that of the install
			if hands {
				return "opened" + line[strings.Index(line, "|")+1:]
			}
			return line[:strings.Index(line, "|")]
		}

		build(1, true)
		out.wait(t, "installing A on a phone", says("started in|"))
		build(2, true)
		out.wait(t, says("reloaded in|"), "(state: 3 kept, 1 reset)")
		build(3, false)
		out.wait(t, says("restarted in|"), "(fresh state)")

		// The app stays while a build fails.
		f.fails = fmt.Errorf("%w: exit status 1", errGoBuild)
		build(4, true)
		out.wait(t, "build failed:\nmain.go:3: oops\n")
		f.fails = errors.New("no key")
		build(5, true)
		out.wait(t, "build failed:\nmain.go:3: oops\nno key\n")

		// It ends by itself, and the next build opens it again.
		f.end <- phoneEnd{2, "crashed"}
		out.wait(t, "A crashed; save a change or press r to open it again")
		f.fails = nil
		build(6, true)
		out.wait(t, "(state: 3 kept, 1 reset)")
		quit()
		d.end()

		want := []string{"install 1", "save", "stop", "install 2", "stop", "install 3", "save", "install 6", "stop"}
		if hands { // an iPhone waits for the app that is open
			want = []string{"install 1", "save", "stop", "quit", "install 2", "stop", "quit", "install 3", "save", "quit", "install 6", "stop"}
		}
		if !slices.Equal(f.did, want) {
			t.Errorf("the phone was asked for %q, want %q", f.did, want)
		}
	}
}

// An iPhone that waits for the open app to end is told of; nothing else is.
func TestInstallPhoneSlow(t *testing.T) {
	wait := installSlow
	installSlow = 5 * time.Millisecond
	t.Cleanup(func() { installSlow = wait })
	for _, hands := range []bool{false, true} {
		said := make(chan string, 1)
		f := &fakePhone{t: t, hands: hands, slow: 100 * time.Millisecond}
		if err := installPhone(t.Context(), f, phonePackage{name: "A"}, func(format string, args ...any) { said <- fmt.Sprintf(format, args...) }); err != nil {
			t.Fatal(err)
		}
		got := ""
		if len(said) > 0 {
			got = <-said
		}
		if strings.Contains(got, "if A is open on the iPhone, close it") != hands {
			t.Errorf("opened by hand %v: it says %q", hands, got)
		}
	}
}

func TestPhoneDevArguments(t *testing.T) {
	o, err := parseDevArgs([]string{"-android", "-device", "s1", "./app"})
	if err != nil || !o.Phone.Android || o.Phone.Device != "s1" || o.Phone.Pkg != "./app" {
		t.Errorf("-android: %+v, %v", o, err)
	}
	o, err = parseDevArgs([]string{"-ios", "-key", "k.pem", "-id", "com.example.a"})
	if err != nil || !o.Phone.IOS || o.Phone.Key != "k.pem" || o.Phone.ID != "com.example.a" || o.Phone.Pkg != "." {
		t.Errorf("-ios: %+v, %v", o, err)
	}
	for args, want := range map[string]string{
		"-ios":                          "give -key",
		"-android -ios -key k":          "give one",
		"-android -key k":               "tela dev signs",
		"-android -web":                 "-web and an Android app",
		"-android --dark":               "the phone's settings",
		"-android --size 10x10":         "the phone's screen",
		"-android --preview X":          "a package main",
		"-android --debug":              "no debugger",
		"-android . arg":                "takes no arguments",
		"-device s1":                    "add -android or -ios",
		"-id com.example.a":             "add -android or -ios",
		"-android -addr localhost:8080": "-addr",
	} {
		if _, err := parseDevArgs(strings.Fields(args)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}
