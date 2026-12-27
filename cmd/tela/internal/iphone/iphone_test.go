package iphone

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

func connect(t *testing.T) *Conn {
	t.Helper()
	c, err := Connect(t.Context(), testUDID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// wantError checks that an error has the words, and never the phone's ID.
func wantError(t *testing.T, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("no error, want one with %q", words)
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("the error is %q, want %q in it", err, w)
		}
	}
	if strings.Contains(err.Error(), testUDID) {
		t.Errorf("the error tells the ID of the phone: %q", err)
	}
}

func TestPhones(t *testing.T) {
	f := newFake(t)
	f.set(func() {
		f.devices = append(f.devices, usbDevice(8, strings.Repeat("a", 40), "USB"), usbDevice(9, strings.Repeat("b", 40), "Network"))
	})
	got, err := Phones(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []Phone{
		{testUDID, "Ana's iPhone", "iPhone16,1", "18.2"},
		{strings.Repeat("a", 40), "Ana's iPhone", "iPhone16,1", "18.2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	// One that says nothing of itself is in the list still.
	f.set(func() { f.refuse["GetValue"], f.record = "GetProhibited", nil })
	if got, err = Phones(t.Context()); err != nil || len(got) != 2 || got[0] != (Phone{UDID: testUDID}) {
		t.Errorf("got %+v, %v", got, err)
	}
	f.set(func() { f.devices = nil })
	if _, err := Phones(t.Context()); !errors.Is(err, ErrNoPhone) {
		t.Errorf("without phones: %v", err)
	}
}

func TestConnect(t *testing.T) {
	f := newFake(t)
	c := connect(t)
	if want := (Phone{testUDID, "Ana's iPhone", "iPhone16,1", "18.2"}); c.Phone() != want {
		t.Errorf("got %+v, want %+v", c.Phone(), want)
	}
	profiles, err := c.Profiles(t.Context())
	if err != nil || len(profiles) != 2 || string(profiles[1]) != "two" {
		t.Errorf("profiles: %q, %v", profiles, err)
	}
	c.Close()
	if _, err := c.Profiles(t.Context()); err == nil {
		t.Error("a closed connection still works")
	}

	// An older pair record, without the ID of the computer.
	record, err := plist.UnmarshalDict(f.record)
	if err != nil {
		t.Fatal(err)
	}
	delete(record, "SystemBUID")
	old, err := plist.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	f.set(func() { f.record = old })
	connect(t)

	for refusal, want := range map[string]string{
		"PasswordProtected":            "unlock it",
		"PairingDialogResponsePending": "tap Trust",
		"InvalidHostID":                "does not trust this computer",
		"SomethingNew":                 "SomethingNew",
	} {
		f.set(func() { f.refuse["StartSession"] = refusal })
		_, err := Connect(t.Context(), testUDID)
		wantError(t, err, want)
	}
	f.set(func() { f.record = nil })
	_, err = Connect(t.Context(), testUDID)
	wantError(t, err, "tap Trust")
	_, err = Connect(t.Context(), "another")
	wantError(t, err, "not among the ones connected")
	f.set(func() { f.devices = nil })
	if _, err = Connect(t.Context(), testUDID); !errors.Is(err, ErrNoPhone) {
		t.Errorf("without phones: %v", err)
	}
}

func TestNoUsbmuxd(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("USBMUXD_SOCKET_ADDRESS", ln.Addr().String())
	// It accepts and does not answer.
	shorten(t, &answerWait, 30*time.Millisecond)
	if _, err := Phones(t.Context()); err == nil || !strings.Contains(err.Error(), "no answer in 30ms") {
		t.Errorf("a silent usbmuxd: %v", err)
	}
	ln.Close()
	if _, err := Phones(t.Context()); err == nil {
		t.Error("no error without usbmuxd")
	}
	wantError(t, noMux("linux", os.ErrNotExist), "apt install usbmuxd", "systemctl start usbmuxd")
	wantError(t, noMux("windows", os.ErrNotExist), "Apple Devices")

	t.Setenv("USBMUXD_SOCKET_ADDRESS", "UNIX:/a/socket")
	if network, address, err := muxAddress(); network != "unix" || address != "/a/socket" || err != nil {
		t.Errorf("got %s %s %v", network, address, err)
	}
	t.Setenv("USBMUXD_SOCKET_ADDRESS", "/a/socket")
	_, err = Phones(t.Context())
	wantError(t, err, "UNIX:path or host:port")
}

// ipa writes a package of more than one chunk.
func ipa(t *testing.T) (path string, content []byte) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "app.ipa")
	content = bytes.Repeat([]byte("0123456789abcdef"), afcChunk/16+100)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path, content
}

const stagedPath = staging + "/tela-" + testApp + ".ipa"

// wantClean checks that the .ipa did not stay on the phone.
func (f *fakePhone) wantClean(t *testing.T) {
	t.Helper()
	f.set(func() {
		if f.files[stagedPath] != nil {
			t.Error("the .ipa stayed on the phone")
		}
	})
}

func TestInstall(t *testing.T) {
	f := newFake(t)
	path, content := ipa(t)
	f.install = func(l *link) {
		for _, percent := range []int{5, 40, 20, 90} { // it goes back at times
			_ = l.send(dict{"Status": "InstallingApplication", "PercentComplete": percent})
		}
		_ = l.send(dict{"Status": "Complete"})
	}
	c := connect(t)
	last, words := -1, []string{}
	err := c.Install(t.Context(), path, testApp, func(percent int, what string) {
		if percent <= last {
			t.Errorf("the progress went from %d to %d", last, percent)
		}
		last = percent
		if len(words) == 0 || words[len(words)-1] != what {
			words = append(words, what)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if last != 100 || !reflect.DeepEqual(words, []string{"copying", "installing"}) {
		t.Errorf("the progress ended at %d with the words %q", last, words)
	}
	f.set(func() {
		if !bytes.Equal(f.staged, content) {
			t.Errorf("the phone got %d bytes, want the %d of the file", len(f.staged), len(content))
		}
	})
	f.wantClean(t)

	wantError(t, c.Install(t.Context(), path, "../com.example", nil), "is not the ID of an app")
}

func TestInstallRefused(t *testing.T) {
	f := newFake(t)
	path, _ := ipa(t)
	c := connect(t)
	for name, want := range map[string]string{
		"ApplicationVerificationFailed":              "provisioning profile",
		"MismatchedApplicationIdentifierEntitlement": "signed by another team",
		"DeviceOSVersionTooLow":                      "iOS 18.2",
		"SomethingNew":                               "could not install",
	} {
		f.set(func() {
			f.install = func(l *link) {
				_ = l.send(dict{"Error": name, "ErrorDescription": "The details of " + testUDID})
			}
		})
		wantError(t, c.Install(t.Context(), path, testApp, nil), want, "the phone says: "+name+": The details of")
		f.wantClean(t)
	}
}

func TestInstallSilent(t *testing.T) {
	f := newFake(t)
	path, _ := ipa(t)
	c := connect(t)
	shorten(t, &installWait, 50*time.Millisecond)
	wantError(t, c.Install(t.Context(), path, testApp, nil), "said nothing", "try again")
	f.wantClean(t)

	// The same when it was going well, and when the caller gives up.
	f.set(func() {
		f.install = func(l *link) {
			_ = l.send(dict{"Status": "InstallingApplication", "PercentComplete": 30})
			_, _ = l.receive()
		}
	})
	wantError(t, c.Install(t.Context(), path, testApp, nil), "said nothing")
	f.wantClean(t)
	installWait = time.Minute
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := c.Install(ctx, path, testApp, func(percent int, _ string) {
		if percent > 50 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled installation: %v", err)
	}
	f.wantClean(t)

	// While copying, when the connection to the files breaks with it.
	ctx, cancel = context.WithCancel(t.Context())
	defer cancel()
	err = c.Install(ctx, path, testApp, func(percent int, _ string) {
		if percent > 0 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled copy: %v", err)
	}
	f.wantClean(t)
}

func TestUnplugged(t *testing.T) {
	f := newFake(t)
	path, _ := ipa(t)
	c := connect(t)
	f.install = func(l *link) {
		_ = l.send(dict{"Status": "InstallingApplication", "PercentComplete": 30})
		f.set(func() { f.devices = nil })
		f.hangUp()
	}
	wantError(t, c.Install(t.Context(), path, testApp, nil), "check the cable")
	if _, _, _, err := c.ReadDocument(t.Context(), testApp, "tela.log", 0); !errors.Is(err, ErrNoPhone) {
		t.Errorf("reading without the phone: %v", err)
	}
}

func TestReadDocument(t *testing.T) {
	f := newFake(t)
	c := connect(t)
	read := func(offset int64) (string, int64, time.Time) {
		t.Helper()
		data, size, created, err := c.ReadDocument(t.Context(), testApp, "tela.log", offset)
		if err != nil {
			t.Fatal(err)
		}
		return string(data), size, created
	}
	want := func(offset int64, data string, size int64, created time.Time) {
		t.Helper()
		d, s, at := read(offset)
		if d != data || s != size || !at.Equal(created) {
			t.Errorf("from %d: got %q, %d, %v; want %q, %d, %v", offset, d, s, at, data, size, created)
		}
	}
	if _, _, _, err := c.ReadDocument(t.Context(), testApp, "tela.log", 0); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("without the file: %v", err)
	}

	first := time.Unix(1_800_000_000, 123_456_789)
	log := &fakeFile{data: []byte("one\n"), birth: first, modified: first}
	f.set(func() { f.files["/Documents/tela.log"] = log })
	want(0, "one\n", 4, first)
	want(4, "", 4, first)
	f.set(func() { log.data, log.modified = []byte("one\ntwo\n"), first.Add(time.Second) })
	want(4, "two\n", 8, first)

	// The app starts again: the new log is empty, and later longer than what
	// was read of the old one. Only its creation tells.
	second := first.Add(time.Minute)
	f.set(func() {
		log = &fakeFile{birth: second, modified: second}
		f.files["/Documents/tela.previous.log"] = f.files["/Documents/tela.log"]
		f.files["/Documents/tela.log"] = log
	})
	want(8, "", 0, second)
	third := second.Add(time.Minute)
	f.set(func() {
		f.files["/Documents/tela.log"] = &fakeFile{data: []byte("one\ntwo\nthree\n"), birth: third, modified: third}
	})
	if _, size, created := read(8); size != 14 || !created.Equal(third) {
		t.Errorf("a longer log of another run: size %d, created %v", size, created)
	}
	want(0, "one\ntwo\nthree\n", 14, third)

	// A phone that does not tell the creation.
	f.set(func() {
		f.files["/Documents/tela.log"] = &fakeFile{data: []byte("one\n"), modified: first}
	})
	want(0, "one\n", 4, first)

	f.set(func() {
		if n := f.opened["com.apple.mobile.house_arrest"]; n != 1 {
			t.Errorf("%d connections to the app's files, want 1", n)
		}
	})
	f.hangUp()
	want(0, "one\n", 4, first) // it connects again

	if _, _, _, err := c.ReadDocument(t.Context(), testApp, "../tela.log", 0); err == nil {
		t.Error("a path out of the Documents was read")
	}
	_, _, _, err := c.ReadDocument(t.Context(), "com.example.other", "tela.log", 0)
	wantError(t, err, "does not have the app")
	f.set(func() { f.apps[testApp] = dict{"CFBundleIdentifier": testApp} })
	f.hangUp()
	_, _, _, err = c.ReadDocument(t.Context(), testApp, "tela.log", 0)
	wantError(t, err, "UIFileSharingEnabled")

	c.Close()
	if _, _, _, err := c.ReadDocument(t.Context(), testApp, "tela.log", 0); err == nil {
		t.Error("a closed connection still reads")
	}
}

// TestReadDocumentSwap has the app start again between the questions of one
// ReadDocument: what comes back is of one file.
func TestReadDocumentSwap(t *testing.T) {
	f := newFake(t)
	c := connect(t)
	at := time.Unix(1_800_000_000, 0)
	put := func(n int) {
		f.files["/Documents/tela.log"] = &fakeFile{data: bytes.Repeat([]byte{byte('a' + n%26)}, 10+n%26), birth: at.Add(time.Duration(n) * time.Second)}
	}
	f.set(func() { put(0) })
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for n := 1; ; n++ {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Microsecond):
				f.set(func() { put(n) })
			}
		}
	}()
	for range 100 {
		data, size, created, err := c.ReadDocument(t.Context(), testApp, "tela.log", 0)
		if err != nil {
			t.Fatal(err)
		}
		n := int(created.Sub(at)/time.Second) % 26
		if size != int64(10+n) || !bytes.Equal(data, bytes.Repeat([]byte{byte('a' + n)}, 10+n)) {
			t.Fatalf("%q of the file %d, of %d bytes", data, n, size)
		}
	}
	close(stop)
	<-stopped
}
