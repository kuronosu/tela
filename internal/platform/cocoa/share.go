package cocoa

import (
	"fmt"

	"github.com/kuronosu/tela/internal/platform"
)

// nsUserCancelledError is NSUserCancelledError (FoundationErrors.h).
const nsUserCancelledError = 3072

// shareError returns what a sharing service that failed with an NSError gives to
// the app: nil when the user canceled, as NSSharingService tells it.
func shareError(domain string, code int, desc string) error {
	if domain == cocoaErrorDomain && code == nsUserCancelledError {
		return nil
	}
	return fmt.Errorf("cocoa: Share: %s (%s %d)", desc, domain, code)
}

// shareTexts returns the texts among the items of s. Its Title is the subject of
// a mail, and shared by itself only when there is nothing else.
func shareTexts(s platform.Share) []string {
	switch {
	case s.Text != "":
		return []string{s.Text}
	case s.URL == "" && len(s.Files) == 0:
		return []string{s.Title}
	}
	return nil
}
