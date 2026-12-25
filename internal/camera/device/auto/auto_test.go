//go:build !js && !cgobindings

package auto

import (
	"errors"
	"testing"

	"github.com/kuronosu/tela/internal/camera/device"
)

func TestDesktop(t *testing.T) {
	if d, err := Driver(); d != nil || !errors.Is(err, device.ErrUnsupported) {
		t.Errorf("%v, %v", d, err)
	}
}
