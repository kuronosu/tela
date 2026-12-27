# selftest

An app that tries Tela by itself on the device where it runs: a phone, a desktop
or a browser. It shows each feature in its own window, acts on it as a finger, a
mouse or a keyboard does, and looks at what came of it: in the tree that screen
readers get, in the pixels of the frame, and in what the system answers. It
starts when it opens, and lists every check with how it ended, what failed
first. Touch one to run it alone.

```sh
CGO_ENABLED=0 go run ./examples/selftest                          # a window
CGO_ENABLED=0 go run ./cmd/tela run -android ./examples/selftest  # the phone connected, or the emulator
CGO_ENABLED=0 go run ./cmd/tela run -ios -key dev.pem ./examples/selftest
CGO_ENABLED=0 go run ./cmd/tela run -web ./examples/selftest      # the browser
CGO_ENABLED=0 go test ./examples/selftest                         # without a screen
CGO_ENABLED=0 go test -run TestChecks/kit ./examples/selftest     # one group
```

Each result is a line of the log, and the last one adds them up:

```
SELFTEST ok   input: a long press (516ms)
SELFTEST FAIL media: HEVC plays (2.1s)
SELFTEST      the picture at 1 s is #000000, want #c81e1e
SELFTEST ends: 97 ok, 1 failed, 12 skipped in 58s
```

- **skip** is for what the device does not have, or did not allow: the line says
  which. The first run asks for the camera, the microphone, the location and
  notifications.
- **?** marks what needs a person: a sound to hear, a dialog of the system to
  answer. "Run all" leaves those out; touch one to run it.
- `-only 'media|sound'` runs the checks whose `group: name` matches, `-exit`
  quits at the end with status 1 if one failed, and `-wait` waits for the button.
  A phone gives no flags to an app: there,
  `tela run -android -ldflags "-X 'main.chosen=^media:'" ./examples/selftest`.

## Adding a check

A check is a name and a function in the file of its group. `t.show` puts
something on the stage, and the rest of [`act.go`](act.go) acts on it. An element
is named by its `TestID` (`#save`) or its role and name (`button Save`).

```go
{name: "a touch clicks", run: func(t *T) {
	t.show(said(func(say func(string)) tela.Node {
		return Button(TestID("b"), OnClick(func() { say("clicked") }), Text("Save"))
	}))
	t.tap("#b")
	t.expect("#said", "clicked")
}},
```

It gives its events to the window where the backend gives its own, so what lies
before that is not tried here: a real touch screen, the system's keyboard
writing. An app outside Tela tests itself with package
[`telatest`](../../telatest); this one reaches into `internal/` for its own window.
