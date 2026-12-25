//go:build cgobindings

package uikit

import (
	"bytes"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/kuronosu/tela/internal/platform"
)

// Secrets are generic passwords of the keychain, whose service is the app ID
// and whose account is the name of the secret. They need no entitlement but the
// application-identifier that every signed app has: it is their access group.
// They can be read from the first time that the phone is unlocked after it
// starts, go to another phone in an encrypted backup, and stay when the user
// removes the app, which finds them if it comes back. They ask the user
// nothing. Any goroutine.

var keychain struct {
	add          func(query objc.ID, result uintptr) int32
	copyMatching func(query objc.ID, result unsafe.Pointer) int32
	update       func(query, attributes objc.ID) int32
	remove       func(query objc.ID) int32
}

var loadKeychain = sync.OnceValue(func() error {
	lib, err := purego.Dlopen(frameworks+"Security.framework/Security", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	for name, fn := range map[string]any{
		"SecItemAdd": &keychain.add, "SecItemCopyMatching": &keychain.copyMatching,
		"SecItemUpdate": &keychain.update, "SecItemDelete": &keychain.remove,
	} {
		if err != nil {
			return err
		}
		var p uintptr
		if p, err = purego.Dlsym(lib, name); err == nil {
			purego.RegisterFunc(fn, p)
		}
	}
	return err
})

// pooled runs f in one thread with an autorelease pool, which a goroutine does
// not have.
func pooled(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := send(send(class("NSAutoreleasePool"), "alloc"), "init")
	defer send(pool, "drain")
	f()
}

// inKeychain calls f with the query of a secret, and returns the error of the
// OSStatus that f returns.
func inKeychain(what, appID, name string, f func(query objc.ID) int32) error {
	if err := loadKeychain(); err != nil {
		return fmt.Errorf("uikit: %s(%q): %w (%w)", what, name, platform.ErrUnsupported, err)
	}
	var status int32
	pooled(func() {
		q := send(class("NSMutableDictionary"), "dictionary")
		put(q, "kSecClass", constant("kSecClassGenericPassword"))
		put(q, "kSecAttrService", nsString(appID))
		put(q, "kSecAttrAccount", nsString(name))
		status = f(q)
	})
	return keychainError(what, name, status)
}

func put(dictionary objc.ID, key string, value objc.ID) {
	send(dictionary, "setObject:forKey:", value, constant(key))
}

func nsData(b []byte) objc.ID {
	if len(b) == 0 {
		return send(class("NSData"), "data")
	}
	return send(class("NSData"), "dataWithBytes:length:", unsafe.Pointer(&b[0]), uint(len(b)))
}

// SetSecret: see platform.Desktop.
func (d desktop) SetSecret(appID, name string, secret []byte) error {
	if err := platform.CheckSecret(appID, name, secret); err != nil {
		return err
	}
	return inKeychain("SetSecret", appID, name, func(q objc.ID) int32 {
		values := send(class("NSMutableDictionary"), "dictionary")
		put(values, "kSecValueData", nsData(secret))
		put(values, "kSecAttrAccessible", constant("kSecAttrAccessibleAfterFirstUnlock"))
		status := keychain.update(q, values)
		if status == errSecItemNotFound {
			send(q, "addEntriesFromDictionary:", values)
			status = keychain.add(q, 0)
		}
		return status
	})
}

// Secret: see platform.Desktop.
func (d desktop) Secret(appID, name string) ([]byte, error) {
	platform.CheckSecretName("Secret", appID, name)
	var out []byte
	err := inKeychain("Secret", appID, name, func(q objc.ID) int32 {
		put(q, "kSecReturnData", send(class("NSNumber"), "numberWithBool:", true))
		put(q, "kSecMatchLimit", constant("kSecMatchLimitOne"))
		data := new(objc.ID) // on the heap, which does not move during the call
		status := keychain.copyMatching(q, unsafe.Pointer(data))
		if status == errSecSuccess && *data != 0 {
			out = []byte{}
			if n := objc.Send[uint](*data, sel("length")); n > 0 {
				out = bytes.Clone(unsafe.Slice((*byte)(cptr(objc.Send[uintptr](*data, sel("bytes")))), n))
			}
			send(*data, "release")
		}
		return status
	})
	if err == nil && out == nil {
		err = errors.New("uikit: Secret: the keychain returned no data")
	}
	return out, err
}

// DeleteSecret: see platform.Desktop.
func (d desktop) DeleteSecret(appID, name string) error {
	platform.CheckSecretName("DeleteSecret", appID, name)
	err := inKeychain("DeleteSecret", appID, name, func(q objc.ID) int32 { return keychain.remove(q) })
	if errors.Is(err, platform.ErrSecretNotFound) {
		return nil
	}
	return err
}
