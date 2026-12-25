package uikit

import (
	"fmt"

	"github.com/kuronosu/tela/internal/platform"
)

// The OSStatus codes of the keychain that mean something to an app
// (SecBase.h).
const (
	errSecSuccess            = 0
	errSecItemNotFound       = -25300
	errSecMissingEntitlement = -34018
)

// keychainError is the error of a call that ended with status. A phone has no
// keychain for an app without an application-identifier, which a signature
// without entitlements leaves out.
func keychainError(what, name string, status int32) error {
	switch status {
	case errSecSuccess:
		return nil
	case errSecItemNotFound:
		return platform.ErrSecretNotFound
	case errSecMissingEntitlement:
		return fmt.Errorf("uikit: %s(%q): the app is signed without an application-identifier, and has no keychain (OSStatus %d): %w", what, name, status, platform.ErrUnsupported)
	}
	return fmt.Errorf("uikit: %s(%q): the keychain answered with OSStatus %d", what, name, status)
}
