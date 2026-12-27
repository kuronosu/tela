//go:build teladev && (android || ios)

package core

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/kuronosu/tela/internal/devloop"
	"github.com/kuronosu/tela/internal/platform"
)

// The child runtime of tela dev -android and -ios (ADR-452): the app is an
// installed one, in its own window, which tela dev replaces by installing the
// next build. The state of ADR-113 goes from one to the other in a file of the
// app's, written when tela dev asks for it through the cable (devloop.Phone) and
// each time that the app leaves the screen. The app shows the build that failed,
// and the panic that ended it when it opens again (devpanel.go). A build of tela
// dev's that lacks devPhone behaves like a normal one.

// devPhone is the devloop.Phone of this build, which tela dev has the linker
// write here.
var devPhone string

// devRT is the child runtime of this program. The UI goroutine's, but for mu.
var devRT struct {
	on    bool
	phone devloop.Phone
	app   *devloop.PhoneApp

	// As in a page (devrun_js.go).
	expect, reported bool
	frames           int

	mu       sync.Mutex
	listener net.Listener
}

func init() {
	// Dev mode, as for any app that tela dev runs: these builds look like
	// those of a release (-trimpath).
	if devPhone != "" && os.Getenv(EnvDev) == "" {
		_ = os.Setenv(EnvDev, "1")
	}
}

// devFile is where the state waits for the next build, and a crash for the next
// start: a folder that stays when an app is installed over itself.
func devFile(kind string) (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "tela-dev."+kind), err
}

// devBackend takes the state of the previous build and starts to listen. The
// backend is the phone's own (nil: platform/auto).
func devBackend(opts *Options) (platform.Backend, error) {
	if devPhone == "" {
		return nil, nil
	}
	p, err := devloop.ParsePhone(devPhone)
	if err != nil {
		return nil, err
	}
	devRT.on, devRT.phone = true, p
	if !p.NoState && (opts.DevSave != nil || opts.DevRestore != nil) {
		RegisterDevState("tela.App.DevState", appDevSave(opts.DevSave), appDevRestore(opts.DevRestore))
	}
	crash := ""
	if file, err := devFile("crash"); err != nil {
		fmt.Fprintf(os.Stderr, "tela dev: the app has no folder to keep its state in: %v\n", err)
	} else if crash, err = p.CatchCrash(file); err != nil {
		fmt.Fprintf(os.Stderr, "tela dev: the app cannot keep what ends it: %v\n", err)
	}
	if crash != "" {
		// The state stays for the next build: this one shows no app yet.
		devPending.crash = crash
	} else if file, err := devFile("state"); err == nil {
		if data := p.TakeState(file); len(data) > 0 {
			SetDevSeed(data)
			devRT.expect = true
		}
	}
	devRT.app = devloop.NewPhoneApp(p, devRT.expect, func(done func(error)) {
		postUpdate(update{postTree: func(t *Tree) { done(devPhoneKeep(t)) }})
	})
	devRT.app.Crash = crash != ""
	devRT.app.Problem = func(problem devloop.Problem) {
		postUpdate(update{postTree: func(t *Tree) {
			t.setDevPanels(func(p *devPanels) { p.problem = problem })
		}})
	}
	go devListen()
	return nil, nil
}

// devPhoneKeep writes the state of t for the next build.
func devPhoneKeep(t *Tree) error {
	if devRT.phone.NoState || t.devCrashed() {
		return nil
	}
	data, _, err := t.CaptureDevState()
	if err != nil {
		return err
	}
	file, err := devFile("state")
	if err != nil {
		return err
	}
	return devRT.phone.KeepState(file, data)
}

// devListen answers tela dev for the life of the app. A phone may take the
// socket from an app that was off the screen: devHandler closes it when the
// app is back, and another is opened here.
func devListen() {
	told := false
	for {
		l, err := devRT.phone.Listen()
		if err != nil {
			if !told {
				told = true
				fmt.Fprintf(os.Stderr, "tela dev: the app cannot listen (%v); its state is kept when it leaves the screen\n", err)
			}
			time.Sleep(time.Second)
			continue
		}
		devRT.mu.Lock()
		devRT.listener = l
		devRT.mu.Unlock()
		_ = devRT.app.Serve(l)
		_ = l.Close()
	}
}

// devHandler is the app's Host, which keeps the state when the app leaves the
// screen: the phone may stop or end it from then on without another word.
type devHandler struct{ *Host }

func (d devHandler) HandleEvent(w platform.Window, e platform.Event) {
	d.Host.HandleEvent(w, e)
	f, ok := e.(platform.FocusEvent)
	if !ok {
		return
	}
	if f.Focused {
		devRT.mu.Lock()
		if devRT.listener != nil {
			_ = devRT.listener.Close()
			devRT.listener = nil
		}
		devRT.mu.Unlock()
		return
	}
	d.tree.ApplyUpdates()
	if err := devPhoneKeep(d.tree); err != nil {
		fmt.Fprintf(os.Stderr, "tela dev: cannot keep the state: %v\n", err)
	}
}

func devRun(b platform.Backend, h *Host) error {
	if !devRT.on {
		return b.Run(h)
	}
	return b.Run(devHandler{h})
}

// devAfterFrame reports the state once the seed of the tree is over, asking
// for the frames it takes when the app is idle.
func devAfterFrame(h *Host) {
	if !devRT.expect || devRT.reported {
		return
	}
	devRT.frames++
	if h.tree.devSeedOpen() && devRT.frames < devReportFrames {
		h.win.RequestFrame()
		return
	}
	devRT.reported = true
	rep := h.tree.DevSeedReport()
	counts := devSeedCounts(rep)
	lines := make([]string, 0, len(rep.Remounted)+len(counts.Lines))
	for _, r := range rep.Remounted {
		lines = append(lines, "state reset: "+r)
	}
	counts.Lines = append(lines, counts.Lines...)
	devRT.app.SetReport(counts)
}

// devChildState reports whether tela dev installed the app, and whether it was
// seeded with the state of a previous build.
func devChildState() (child, reload bool) { return devRT.on, devRT.expect }

func devRecover()         {}
func devToolsFrame(*Host) {} // the tools socket is the desktop's
func devAssetAdded(fs.FS) {} // a phone reads no directory of the developer's

func devNewWindow(b platform.Backend, wo platform.WindowOptions, _ *Element) (platform.Window, error) {
	return b.NewWindow(wo)
}
