package uikit

import (
	"errors"
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

func TestKeychainError(t *testing.T) {
	if err := keychainError("Secret", "x", errSecSuccess); err != nil {
		t.Error(err)
	}
	for status, want := range map[int32]error{errSecItemNotFound: platform.ErrSecretNotFound, errSecMissingEntitlement: platform.ErrUnsupported} {
		if err := keychainError("Secret", "x", status); !errors.Is(err, want) {
			t.Errorf("%d: %v, want %v", status, err, want)
		}
	}
	if err := keychainError("Secret", "x", -50); err == nil || errors.Is(err, platform.ErrUnsupported) || errors.Is(err, platform.ErrSecretNotFound) {
		t.Errorf("another status: %v", err)
	}
}
