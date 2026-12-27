//go:build !js && !cgobindings

package auto

import (
	"errors"
	"runtime"
	"slices"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
)

func TestDriver(t *testing.T) {
	d, err := Driver()
	if slices.Contains([]string{"darwin", "linux", "windows"}, runtime.GOOS) {
		if d == nil || err != nil {
			t.Errorf("%v, %v", d, err)
		}
	} else if d != nil || !errors.Is(err, device.ErrUnsupported) {
		t.Errorf("%v, %v", d, err)
	}
}
