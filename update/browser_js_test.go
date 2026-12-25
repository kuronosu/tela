package update

import (
	"errors"
	"testing"
)

func TestCheckInABrowser(t *testing.T) {
	if _, err := findInstall(""); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("%v, want ErrNotInstalled", err)
	}
}
