package uikit

import "testing"

func TestShareError(t *testing.T) {
	if err := shareError("NSCocoaErrorDomain", 3072, "canceled"); err != nil {
		t.Errorf("the user canceled: %v", err)
	}
	if err := shareError("NSCocoaErrorDomain", 260, "no file"); err == nil || err.Error() != "uikit: Share: no file (NSCocoaErrorDomain 260)" {
		t.Errorf("got %v", err)
	}
}
