//go:build teladev && js

package core

import (
	"encoding/base64"
	"fmt"
	"io/fs"
	"os"
	"syscall/js"

	"github.com/kuronosu/tela/internal/devloop"
	"github.com/kuronosu/tela/internal/platform"
)

// The child runtime of tela dev -web (ADR-350): the app runs in a page that
// the dev script reloads after each good build. The page's sessionStorage
// carries the state of ADR-113 across the reload, so nothing here talks to
// the supervisor: the script puts the snapshot of the previous build in
// telaDev.state (base64) before the program starts, and calls telaDev.save
// for the next one. A panic needs no hook: the program prints it and exits
// with status 2, which the page's loader sees. Without TELA_DEVLOOP (set by
// the script) the binary behaves like a normal build.

// devRT is the child runtime of this program; the UI goroutine's.
var devRT struct {
	on, noState bool
	// expect is set when the program was seeded with a snapshot; the
	// report is written once, after at most devReportFrames frames.
	expect, reported bool
	frames           int
}

// devShared is the object the dev script and the program share.
func devShared() js.Value { return js.Global().Get("telaDev") }

// devBackend seeds the state of the previous build. The backend is the
// browser's own (nil: platform/auto).
func devBackend(opts *Options) (platform.Backend, error) {
	if os.Getenv(devloop.EnvChild) != "1" || !devShared().Truthy() {
		return nil, nil
	}
	devRT.on = true
	if devRT.noState = os.Getenv(devloop.EnvNoState) == "1"; devRT.noState {
		return nil, nil
	}
	if opts.DevSave != nil || opts.DevRestore != nil {
		RegisterDevState("tela.App.DevState", appDevSave(opts.DevSave), appDevRestore(opts.DevRestore))
	}
	s := devShared().Get("state")
	if s.Type() != js.TypeString {
		return nil, nil
	}
	data, err := base64.StdEncoding.DecodeString(s.String())
	if err != nil {
		fmt.Fprintf(os.Stderr, "tela dev: the state of the previous build is damaged (%v); the app starts fresh\n", err)
		return nil, nil
	}
	SetDevSeed(data)
	devRT.expect = len(data) > 0
	return nil, nil
}

// devRun runs the event loop, with telaDev.save(done) calling done with the
// app's state in base64, or with null when it cannot be captured.
func devRun(b platform.Backend, h *Host) error {
	if devRT.on && !devRT.noState {
		save := js.FuncOf(func(_ js.Value, args []js.Value) any {
			CaptureAppDevState(func(data []byte, _ DevStateReport, err error) {
				if err != nil {
					fmt.Fprintf(os.Stderr, "tela dev: cannot keep the state: %v\n", err)
					args[0].Invoke(nil)
					return
				}
				args[0].Invoke(base64.StdEncoding.EncodeToString(data))
			})
			return nil
		})
		defer save.Release()
		devShared().Set("save", save)
		defer devShared().Delete("save")
	}
	return b.Run(h)
}

// devAfterFrame gives telaDev.report the state report once the seed of the
// tree is over, asking for the frames it takes when the app is idle.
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
	report := devShared().Get("report")
	if report.Type() != js.TypeFunction {
		return
	}
	rep := h.tree.DevSeedReport()
	counts := devSeedCounts(rep)
	lines := []any{}
	for _, r := range rep.Remounted {
		lines = append(lines, "state reset: "+r)
	}
	for _, l := range counts.Lines {
		lines = append(lines, l)
	}
	report.Invoke(counts.Kept, counts.Reset, lines)
}

// devChildState reports whether the program runs under tela dev, and
// whether it was seeded with the state of a previous build.
func devChildState() (child, reload bool) { return devRT.on, devRT.expect }

func devRecover()         {} // the loader sees the exit and shows what was printed
func devToolsFrame(*Host) {} // the tools socket is the desktop's
func devAssetAdded(fs.FS) {} // a page reads no directory of the developer's

func devNewWindow(b platform.Backend, wo platform.WindowOptions, _ *Element) (platform.Window, error) {
	return b.NewWindow(wo)
}
