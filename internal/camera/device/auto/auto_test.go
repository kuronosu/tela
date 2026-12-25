//go:build !js

package auto

import (
	"errors"
	"runtime"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
)

func TestDriver(t *testing.T) {
	d, err := Driver()
	if runtime.GOOS == "linux" || runtime.GOOS == "windows" {
		if d == nil || err != nil {
			t.Errorf("%v, %v", d, err)
		}
	} else if d != nil || !errors.Is(err, device.ErrUnsupported) {
		t.Errorf("%v, %v", d, err)
	}
}
