# Phones (experimental)

Tela runs on Android and on an iPhone, as an **experiment**: it is part of every
release, and anything of it may change in the next one. It has run on **one
iPhone** (an iPhone 17 with iOS 27) and in the **Android emulator** (Android 16),
and on no Android phone yet.

An app does not change: the same package that opens a window on a computer is an
app on a phone, with the same layout, text and pixels. What the other pages say
is true there too, but for what this one says. An app for a computer carries
nothing of this, and is built as always.

## What you need

- **Go 1.28, only for the phone's build.** You go on with Go 1.27 or later: when
  yours is older than 1.28, `tela` says so and has the `go` command download one
  the first time (about 265 MB on the disk), and uses it for that build only. Your
  `go.mod` and your Go stay as they are. Until Go 1.28 is released, in February
  2027 by its plan, it is the release candidate `go1.28rc1`.
- **LLVM's linker, LLD**: `ld.lld` for Android and `ld64.lld` for an iPhone. It is
  the package `lld` of Debian, Ubuntu, Fedora, Arch and Homebrew, and part of LLVM
  on Windows.
- **`adb`** to install on Android.

Nothing else, from any system: no Xcode, Android SDK, JDK or C compiler. It was
tried from Linux.

**Build with `tela build`, not with `go build`.** The `go` command alone fails with
`requires external (cgo) linking`, or, for `GOOS=android GOARCH=arm64`, makes a
program that is no app: it stops as it starts and names `tela build -android`.

Go's own support for this (`GOEXPERIMENT=cgobindings`) is an experiment too, and a
later Go may change it.

## An ID for the app

A phone installs an app under its ID. Set `AppID` in `tela.App`, such as
`"com.example.myapp"`, or pass `-id`. Android takes no hyphens in it.

## On Android

Turn on USB debugging in the phone and connect it by cable, or start an emulator.

```bash
# Build it, install it, open it and show its log
tela run -android -id com.example.myapp .
# Only write the .apk
tela build -android -id com.example.myapp .
```

It is for Android 12 or later. Without `-key` the app is signed with a debug key
of your computer: keep a key of your own for an app that you give to others, since
a phone updates an app only with the key that signed it.

## On an iPhone

Turn on developer mode in the iPhone and connect it by cable.

```bash
tela run -ios -key dev.pem -id com.example.myapp .
```

`dev.pem` is the private key of your development certificate, and the provisioning
profile comes from the phone, or from `-profile`. Tela asks for no Apple account:
make the certificate and the profile in Apple's developer site, with Xcode or with
a tool of yours, or sign with a command, `-sign-cmd`. You open the app yourself,
and its log comes to the terminal. `tela build -ios` writes the `.ipa`.

It is built for iOS 15 or later, and only iOS 27 has been tried.

## While you write it

`tela dev -android` and `tela dev -ios -key dev.pem` install the app again at each
save, with the state of its components. On an iPhone you open it again yourself.
[CLI](CLI) has every flag.

## What works

As in [Platform Support](Platform-Support): **Partly** has a condition, in the
notes under the table.

| | Android | iPhone |
|---|---|---|
| Drawing on the GPU, or else on the CPU | Yes | Yes |
| Touch, with several fingers | Yes | Yes |
| The on-screen keyboard | Yes | Partly |
| Staying out of the bars, the cutouts and the keyboard | Yes | Yes |
| Selecting text, with the system's menu | Yes | Yes |
| Dark mode, reduced motion, the system's text size | Yes | Yes |
| The clipboard | Partly | Partly |
| Screen readers (TalkBack, VoiceOver) | Partly | Partly |
| Opening and saving files | Partly | Partly |
| Notifications | Partly | Partly |
| Secrets, sharing, opening links, keeping the screen on | Yes | Yes |
| Sound, playing and recording | Partly | Partly |
| Video: H.264, HEVC, VP9, AV1 | Partly | Partly |
| Video: VP8 | Yes | No |
| The camera and the location | Partly | Partly |
| Links that open the app, printing, choosing a folder | No | No |
| Packages for the Play Store and the App Store | No | No |

- **Keyboard:** typing and composing work; the corrections, dictation and hardware
  keys of an iPhone were not tried.
- **Clipboard:** text only.
- **Screen readers:** VoiceOver reads and works buttons, switches, fields and
  scrolling; a slider was not tried. On Android a test does what TalkBack asks;
  TalkBack itself was not tried.
- **Files:** what the user opens is a copy, gone at the next start.
- **Notifications:** only while the app runs.
- **Sound:** not in the background.
- **Video:** with the decoders of the phone. An iPhone plays AV1 and VP9 where its
  chip does. `-codecs` adds Tela's own of VP8, VP9 and AV1.
- **Camera and location:** an app needs `Services.Camera` and `Services.Location`
  in `tela.App`. The camera was tried upright on the iPhone, and on Android in the
  emulator.

A tray, native menus, global shortcuts and a second window are of a computer: there
the calls return an error that wraps `ErrUnsupported`.

## Does it work on yours?

A report from an Android phone is what helps most. `examples/selftest` tries some
150 parts of Tela by itself in a minute, and lists what fails:

```bash
git clone https://github.com/kuronosu/tela && cd tela
go run ./cmd/tela run -android ./examples/selftest
```

[Open an issue](https://github.com/kuronosu/tela/issues) with the lines that say
`SELFTEST` and the model of the phone.
