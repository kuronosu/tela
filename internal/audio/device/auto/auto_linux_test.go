//go:build linux && !android

package auto

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/kuronosu/tela/internal/audio/device"
)

func TestNoServer(t *testing.T) {
	t.Setenv("PULSE_SERVER", filepath.Join(t.TempDir(), "none"))
	if d, err := Open("", ""); d != nil || !errors.Is(err, device.ErrNoDevice) {
		t.Errorf("without a server: %v, %v", d, err)
	}
}
