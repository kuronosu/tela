//go:build darwin

package cocoa

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

// TestShare makes the pickers, which it never shows, and tells their delegate
// what macOS would.
func TestShare(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a file.txt")
	if err := os.WriteFile(file, []byte("shared"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := newBackend(t)
	d := b.Desktop().(platform.ShareDesktop)
	var got []string
	steps := []struct {
		name string
		tell func(r *shareRequest, picker, service darwin.ID)
		want string
	}{
		{"closed", func(r *shareRequest, picker, _ darwin.ID) {
			darwin.Send(r.delegate, darwin.Sel("sharingServicePicker:didChooseSharingService:"), picker, darwin.ID(0))
		}, "false <nil>"},
		{"shared", func(r *shareRequest, picker, service darwin.ID) {
			if got := darwin.Send(r.delegate, darwin.Sel("sharingServicePicker:delegateForSharingService:"), picker, service); got != r.delegate {
				t.Errorf("the service's delegate is %#x, want %#x", got, r.delegate)
			}
			if service != 0 {
				if got := darwin.GoString(darwin.Send(service, darwin.Sel("subject"))); got != "A título" {
					t.Errorf("the service's subject is %q", got)
				}
			}
			scope := new(int)
			if got := darwin.Send(r.delegate, darwin.Sel("sharingService:sourceWindowForShareItems:sharingContentScope:"), service, darwin.ID(0), unsafe.Pointer(scope)); got != r.w.ns {
				t.Errorf("the source window is %#x, want %#x", got, r.w.ns)
			}
			darwin.Send(r.delegate, darwin.Sel("sharingService:didShareItems:"), service, darwin.ID(0))
			// Again: the request has answered.
			darwin.Send(r.delegate, darwin.Sel("sharingService:didShareItems:"), service, darwin.ID(0))
		}, "true <nil>"},
		{"canceled", func(r *shareRequest, _, service darwin.ID) {
			darwin.Send(r.delegate, darwin.Sel("sharingService:didFailToShareItems:error:"), service, darwin.ID(0), nsError(cocoaErrorDomain, nsUserCancelledError))
		}, "false <nil>"},
		{"failed", func(r *shareRequest, _, service darwin.ID) {
			darwin.Send(r.delegate, darwin.Sel("sharingService:didFailToShareItems:error:"), service, darwin.ID(0), nsError(posixErrorDomain, 5))
		}, "false error"},
		{"replaced", func(r *shareRequest, _, _ darwin.ID) { r.end(true) }, "false <nil>"},
		{"replaced once chosen", func(r *shareRequest, picker, _ darwin.ID) {
			darwin.Send(r.delegate, darwin.Sel("sharingServicePicker:didChooseSharingService:"), picker, r.delegate) // any object
			r.end(true)
		}, "true <nil>"},
	}
	var want []string
	for _, s := range steps {
		want = append(want, s.name+": "+s.want)
	}
	desktopRun(t, b, 30*time.Second, func(w *Window) {
		s := platform.Share{Parent: w, Title: "A título", Text: "Un texto", URL: "https://telaui.dev/?q=a%20b", Files: []string{file}}
		checkShareItems(t, s)
		var service darwin.ID // 0 without a mail program
		if name := darwin.AppKitString("NSSharingServiceNameComposeEmail"); name != 0 {
			service = darwin.SendClass(darwin.GetClass("NSSharingService"), darwin.Sel("sharingServiceNamed:"), name)
		}
		t.Logf("the mail service: %#x", service)
		for _, step := range steps {
			r, err := b.newShare(s, w, func(shared bool, err error) {
				if err != nil {
					t.Logf("%s: %v", step.name, err)
					err = errors.New("error")
				}
				got = append(got, fmt.Sprintf("%s: %t %v", step.name, shared, err))
			})
			if err != nil {
				t.Errorf("%s: %v", step.name, err)
				continue
			}
			step.tell(r, r.picker, service)
			if r.done != nil {
				t.Errorf("%s: the request did not answer", step.name)
			}
		}
		if len(shares.m) != 0 {
			t.Errorf("%d requests are left", len(shares.m))
		}
		never := func(bool, error) { t.Error("done ran for a request that was refused") }
		for name, s := range map[string]platform.Share{
			"nothing":      {Parent: w},
			"no window":    {Text: "a"},
			"no such file": {Parent: w, Files: []string{file + ".missing"}},
		} {
			err := d.Share(s, never)
			t.Logf("%s: %v", name, err)
			if err == nil || name == "no such file" && !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Share of %s = %v, want an error", name, err)
			}
		}
		// One that is open when Run returns.
		if r, err := b.newShare(s, w, never); err != nil {
			t.Error(err)
		} else {
			b.desk.shareEnd = r.end
		}
	}, func(*Window, platform.Event) bool { return len(got) >= len(want) || t.Failed() })
	if !slices.Equal(got, want) {
		t.Errorf("the answers are %q, want %q", got, want)
	}
	if len(shares.m) != 0 {
		t.Errorf("%d requests outlived Run", len(shares.m))
	}
}

// checkShareItems reads the items of s, which has one of each kind, back.
func checkShareItems(t *testing.T, s platform.Share) {
	t.Helper()
	items, err := shareItems(s)
	if err != nil {
		t.Errorf("shareItems: %v", err)
		return
	}
	list := darwin.ArrayItems(items)
	if len(list) != 3 {
		t.Errorf("%d items, want 3", len(list))
		return
	}
	isFile := func(u darwin.ID) bool { return darwin.SendBool(u, darwin.Sel("isFileURL")) }
	if got := darwin.GoString(list[0]); got != s.Text {
		t.Errorf("the text is %q, want %q", got, s.Text)
	}
	if got := darwin.GoString(darwin.Send(list[1], darwin.Sel("absoluteString"))); got != s.URL || isFile(list[1]) {
		t.Errorf("the URL is %q, want %q", got, s.URL)
	}
	if got := darwin.URLPath(list[2]); got != s.Files[0] || !isFile(list[2]) {
		t.Errorf("the file is %q, want %q", got, s.Files[0])
	}
}

// nsError returns an autoreleased NSError.
func nsError(domain string, code int) darwin.ID {
	return darwin.SendClass(darwin.GetClass("NSError"), darwin.Sel("errorWithDomain:code:userInfo:"), darwin.AutoString(domain), code, darwin.ID(0))
}
