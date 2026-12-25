package uikit

import "fmt"

// shareError is the error of an activity, nil when the user canceled there
// (NSUserCancelledError).
func shareError(domain string, code int, text string) error {
	if domain == "NSCocoaErrorDomain" && code == 3072 {
		return nil
	}
	return fmt.Errorf("uikit: Share: %s (%s %d)", text, domain, code)
}
