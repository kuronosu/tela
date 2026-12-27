// Command selftest tries the features of Tela on the device where it runs, by
// itself: a phone, a desktop or a browser. It shows each one in its window, acts
// on it as a finger or a keyboard does, and looks at what happened in the tree
// and in the pixels of the frame. README.md says how to run it and how to add a
// check.
//
// It is the one example that imports packages of Tela's internal folder: only
// from there can an app act on its own window (drive.go).
package main

import (
	"flag"
	"fmt"
	"os"
	"regexp"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
)

// App is the window, and what tela build reads.
var App = tela.App{
	Title: "Tela selftest", AppID: "dev.telaui.selftest", Width: 412, Height: 860,
	RootClass: "bg-background text-foreground",
	Root:      tela.C(screen),
	Services: tela.Services{
		Camera:        "To try the camera",
		Microphone:    "To try recording",
		Location:      "To try the location",
		Notifications: true,
		Secrets:       true,
		Network:       true,
		// For the check of a shortcut, which a person runs.
		GlobalShortcuts: true,
	},
}

// chosen is the default of -only. A phone gives an app no arguments, so a build
// for one has it from the linker: -ldflags "-X main.chosen=media".
var chosen string

func main() {
	wait := flag.Bool("wait", false, "wait for the button instead of starting at once")
	only := flag.String("only", chosen, "run only the checks whose \"group: name\" matches this regular expression")
	exit := flag.Bool("exit", false, "quit at the end, with status 1 when a check fails")
	flag.Parse()
	match, err := regexp.Compile(*only)
	if err != nil {
		fmt.Fprintln(os.Stderr, "selftest: -only:", err)
		os.Exit(2)
	}
	main := newRunner(core.Running)
	if !*wait {
		go func() {
			main.waitReady()
			failed := main.run(func(c check) bool { return match.MatchString(c.String()) })
			if *exit {
				if failed > 0 {
					os.Exit(1)
				}
				tela.Quit()
			}
		}()
	}
	tela.Main(App)
}
