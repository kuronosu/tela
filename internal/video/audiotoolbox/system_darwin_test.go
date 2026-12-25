package audiotoolbox

import "testing"

// The framework has the functions. Package videotoolbox has the test that decodes.
func TestLoad(t *testing.T) {
	if err := load(); err != nil {
		t.Fatal(err)
	}
}
