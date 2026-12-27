package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kuronosu/tela/internal/devloop"
)

// phoneDevice is a phone connected to this computer (ADR-452): an androidTarget
// or an iosTarget.
type phoneDevice interface {
	name() string
	// opens says that follow opens the app; on an iPhone the user does.
	opens() bool
	// pack builds the app of opts with the folder work, for the tela command
	// that is named.
	pack(ctx context.Context, goBin string, opts buildOptions, command, work string, stderr io.Writer) (phonePackage, error)
	// install puts it on the phone, over the one there, which ends.
	install(ctx context.Context, p phonePackage) error
	// follow copies the log of the app to stdout until the app ends, if that
	// can be known, or ctx does, which stops an app that follow opened.
	follow(ctx context.Context, p phonePackage, stdout io.Writer) (phoneEnd, error)
	// devPort is a devloop.Phone's Port for a session of tela dev, and dial
	// calls the app there.
	devPort() int
	dial(ctx context.Context, p devloop.Phone) (net.Conn, error)
	close()
}

// phonePackage is an .apk or an .ipa.
type phonePackage struct{ file, id, name string }

// phoneEnd is how an app ended: its status and words that follow its name, ""
// when it did not end by itself.
type phoneEnd struct {
	status int
	how    string
}

// phoneCrash is the status of an app that crashed, a Go program's after a panic.
const phoneCrash = 2

// connectPhone finds the phone of opts, and reads the keys.
func connectPhone(ctx context.Context, opts buildOptions) (phoneDevice, error) {
	if opts.IOS {
		t, err := connectIOS(ctx, opts)
		if err != nil {
			return nil, err
		}
		return t, nil
	}
	t, err := connectAndroid(opts)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// installSlow is after how long installPhone says why it may wait; tests shorten it.
var installSlow = 8 * time.Second

// installPhone installs an app. An iPhone says nothing while it waits for the app that is
// open to end.
func installPhone(ctx context.Context, phone phoneDevice, p phonePackage, say func(format string, args ...any)) error {
	if !phone.opens() {
		t := time.AfterFunc(installSlow, func() { say("still installing: if %s is open on the iPhone, close it", p.name) })
		defer t.Stop()
	}
	return phone.install(ctx, p)
}

// runPhone implements tela run -android and -ios.
func runPhone(goBin string, opts buildOptions, stdout, stderr io.Writer) (int, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	// Before the build, which takes longer.
	phone, err := connectPhone(ctx, opts)
	if err != nil {
		return 1, err
	}
	defer phone.close()
	work, err := os.MkdirTemp("", "tela-phone-")
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(work)
	p, err := phone.pack(ctx, goBin, opts, "run", work, stderr)
	if err != nil {
		return 1, err
	}
	fmt.Fprintf(stderr, "installing %s on %s\n", p.name, phone.name())
	say := func(format string, args ...any) { fmt.Fprintf(stderr, format+"\n", args...) }
	if err := installPhone(ctx, phone, p, say); err != nil {
		return 1, err
	}
	if !phone.opens() {
		fmt.Fprintf(stderr, "installed: open %s on the iPhone, and its log comes here; Ctrl+C ends the log, not the app\n", p.name)
	}
	end, err := phone.follow(ctx, p, stdout)
	if err != nil {
		return 1, err
	}
	if end.how != "" {
		fmt.Fprintf(stderr, "%s %s\n", p.id, end.how)
	}
	return end.status, nil
}
