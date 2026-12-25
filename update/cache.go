package update

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kuronosu/tela/desktop"
)

// staleAfter is how long a file of the update cache stays without use. Another
// process of the app may be downloading or unpacking a younger one.
const staleAfter = 24 * time.Hour

// downloaded has the files that Download gave this process, which may still
// Apply them. Guarded by stateMu.
var downloaded = map[string]bool{}

// cacheDir is the folder of the downloads and of what is unpacked, made when it
// is missing.
func cacheDir() (string, error) {
	dir, err := desktop.CacheDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "update")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// cleanCache removes what earlier updates left in the cache: downloads that were
// not applied, whole or not, and folders that a killed Apply was unpacking. The
// download with the SHA-256 keep, which is the one offered now, stays. Call it
// with stateMu held.
func cleanCache(keep string) {
	dir, err := desktop.CacheDir()
	if err != nil {
		return
	}
	dir = filepath.Join(dir, "update")
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		sum := strings.TrimSuffix(e.Name(), ".part")
		if b, err := hex.DecodeString(sum); err != nil || len(b) != 32 {
			if !strings.HasPrefix(sum, stagePrefix) {
				continue
			}
		} else if strings.EqualFold(sum, keep) || downloaded[p] {
			continue
		}
		if info, err := e.Info(); err == nil && now().Sub(info.ModTime()) > staleAfter {
			os.RemoveAll(p)
		}
	}
}

// ready is the end of a Download, whose verified file is at path.
func (u *Update) ready(path string) {
	u.file = path
	stateMu.Lock()
	downloaded[path] = true
	stateMu.Unlock()
}
