//go:build android && cgobindings

package android

import "C"

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/kuronosu/tela/internal/platform"
)

// Secrets are files of the app enciphered with AES-GCM by the system's keystore
// (Secrets.java), whose key stays in the phone's secure hardware. They are out
// of the backups, since the key is: Android's folder for that is no_backup,
// beside the one of the files (Context.getNoBackupFilesDir).
//
// The methods run on any goroutine, the UI thread too, and wait: the answer
// comes from Android's main thread, which waits for no goroutine here.
var secrets = sync.OnceValue(func() *vault {
	return &vault{
		dir:    filepath.Join(filepath.Dir(os.Getenv("HOME")), "no_backup", "tela-secrets"),
		seal:   func(data, about []byte) ([]byte, error) { return ciphers.ask("seal", data, about) },
		unseal: func(data, about []byte) ([]byte, error) { return ciphers.ask("unseal", data, about) },
	}
})

// SetSecret: see platform.Desktop.
func (d desktop) SetSecret(appID, name string, secret []byte) error {
	if err := platform.CheckSecret(appID, name, secret); err != nil {
		return err
	}
	return secretError("SetSecret", name, secrets().set(appID, name, secret))
}

// Secret: see platform.Desktop.
func (d desktop) Secret(appID, name string) ([]byte, error) {
	platform.CheckSecretName("Secret", appID, name)
	b, err := secrets().get(appID, name)
	return b, secretError("Secret", name, err)
}

// DeleteSecret: see platform.Desktop.
func (d desktop) DeleteSecret(appID, name string) error {
	platform.CheckSecretName("DeleteSecret", appID, name)
	return secretError("DeleteSecret", name, secrets().remove(appID, name))
}

func secretError(what, name string, err error) error {
	if err == nil || errors.Is(err, platform.ErrSecretNotFound) {
		return err
	}
	return fmt.Errorf("android: %s(%q): %w", what, name, err)
}

// cipherWait is for a keystore that is busy, or an Activity that is not there:
// one that ended while the process lives on.
const cipherWait = 30 * time.Second

// ciphers are the questions to the keystore that wait for the answer.
var ciphers = cipherCalls{open: map[int32]chan<- cipherReply{}}

type cipherCalls struct {
	mu   sync.Mutex
	last int32
	open map[int32]chan<- cipherReply
}

type cipherReply struct {
	text string // in base 64, or why not
	how  int32
}

// How it ended. Keep in step with Secrets.java.
const (
	cipherDone = iota
	cipherLost
	cipherFailed
)

func (c *cipherCalls) ask(kind string, data, about []byte) ([]byte, error) {
	reply := make(chan cipherReply, 1)
	c.mu.Lock()
	c.last++
	id := c.last
	c.open[id] = reply
	c.mu.Unlock()
	text := base64.StdEncoding.EncodeToString
	host.request(request(kind, strconv.Itoa(int(id)), text(about), text(data)))
	select {
	case r := <-reply:
		switch r.how {
		case cipherDone:
			return base64.StdEncoding.DecodeString(r.text)
		case cipherLost:
			return nil, errLost
		}
		return nil, errors.New("the keystore: " + r.text)
	case <-time.After(cipherWait):
		c.take(id)
		return nil, fmt.Errorf("the keystore did not answer in %v", cipherWait)
	}
}

func (c *cipherCalls) take(id int32) chan<- cipherReply {
	c.mu.Lock()
	defer c.mu.Unlock()
	reply := c.open[id]
	delete(c.open, id)
	return reply
}

// Java_dev_telaui_Shim_ciphered is the answer to a seal or an unseal.
//
//export Java_dev_telaui_Shim_ciphered
func Java_dev_telaui_Shim_ciphered(env, class unsafe.Pointer, id, how int32) {
	text := string(utf16.Decode(host.taken16()))
	if reply := ciphers.take(id); reply != nil {
		reply <- cipherReply{text, how}
	}
}
