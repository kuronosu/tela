package web

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/platformtest"
)

// TestConformance runs in a page: TestLiveConformance of live_test.go
// builds this package's tests for the browser and runs them there.
func TestConformance(t *testing.T) {
	platformtest.Run(t, platformtest.Config{New: func(t *testing.T) platform.Backend {
		b, err := New()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}})
}
