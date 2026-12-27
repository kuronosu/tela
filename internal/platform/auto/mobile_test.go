package auto

import (
	"go/build"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const module = "github.com/kuronosu/tela"

// TestMobileLinksNoDesktopBackend walks the imports of Tela's public
// packages as an android and an ios build see them. GOOS=android satisfies
// the linux build tag and GOOS=ios the darwin one, so a file chosen by a
// bare "linux" or "darwin" puts the desktop's windows, buses and drivers
// into a phone's program (ADR-393). go/build reads the files itself: the go
// command refuses to list an ios program without a linker.
func TestMobileLinksNoDesktopBackend(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("the module's root: %v", err)
	}
	desktop := []string{
		module + "/internal/platform/wayland", module + "/internal/platform/x11",
		module + "/internal/platform/cocoa", module + "/internal/platform/internal/freedesktop",
		module + "/internal/audio/device/pulse", module + "/internal/audio/device/coreaudio",
		module + "/internal/darwin", module + "/internal/gamepad/evdev", module + "/internal/camera/device/v4l2", module + "/internal/video/ffmpeg",
		"github.com/godbus/dbus", "github.com/ebitengine/purego",
	}
	for _, goos := range []string{"android", "ios"} {
		t.Run(goos, func(t *testing.T) {
			ctx := build.Default
			ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled, ctx.BuildTags = goos, "arm64", false, nil
			from := map[string]string{} // package -> who imports it
			var visit func(path string)
			visit = func(path string) {
				p, err := ctx.ImportDir(filepath.Join(root, strings.TrimPrefix(path, module)), 0)
				if err != nil {
					t.Errorf("%s: %v", path, err)
					return
				}
				for _, imp := range p.Imports {
					if _, seen := from[imp]; seen {
						continue
					}
					from[imp] = path
					for _, d := range desktop {
						if imp == d || strings.HasPrefix(imp, d+"/") {
							t.Errorf("%s reaches %s, imported by %s", goos, imp, path)
						}
					}
					if imp == module || strings.HasPrefix(imp, module+"/") {
						visit(imp)
					}
				}
			}
			for _, pkg := range []string{"", "/h", "/desktop", "/audio", "/video", "/camera", "/update", "/router", "/oauth", "/web", "/i18n", "/aria", "/kit"} {
				visit(module + pkg)
			}
			if len(from) < 50 {
				t.Errorf("only %d packages visited: the walk is broken", len(from))
			}
		})
	}
}
