package android

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/kuronosu/tela/internal/platform"
)

// errLost is the error of what cannot be deciphered any more: the key is gone,
// or the file is not what was written.
var errLost = errors.New("the key of the secret is gone")

// vault keeps the secrets, a file for each, enciphered with a key that the
// program never sees (Secrets.java). about names the secret: it goes with the
// text, so a file does not pass for another. Safe from any goroutine.
type vault struct {
	dir          string
	seal, unseal func(data, about []byte) ([]byte, error)
	mu           sync.Mutex
}

func (v *vault) file(appID, name string) (path string, about []byte) {
	about = []byte(appID + "\x00" + name)
	sum := sha256.Sum256(about)
	return filepath.Join(v.dir, hex.EncodeToString(sum[:])), about
}

func (v *vault) set(appID, name string, secret []byte) error {
	path, about := v.file(appID, name)
	v.mu.Lock()
	defer v.mu.Unlock()
	b, err := v.seal(secret, about)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(v.dir, 0o700); err != nil {
		return err
	}
	// The earlier value stays until the new one is whole.
	f, err := os.CreateTemp(v.dir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	err = errors.Join(err, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (v *vault) get(appID, name string) ([]byte, error) {
	path, about := v.file(appID, name)
	v.mu.Lock()
	defer v.mu.Unlock()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, platform.ErrSecretNotFound
	}
	if err != nil {
		return nil, err
	}
	b, err = v.unseal(b, about)
	if errors.Is(err, errLost) {
		return nil, platform.ErrSecretNotFound // nobody can read it: the app has to ask again
	}
	return b, err
}

func (v *vault) remove(appID, name string) error {
	path, _ := v.file(appID, name)
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
