package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kuronosu/tela/internal/delta"
)

// noise returns n bytes that do not compress.
func noise(seed uint64, n int) string {
	r := rand.New(rand.NewPCG(seed, 0))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return string(b)
}

// patch serves a patch that makes next from old and returns it.
func (f *fixture) patch(from string, old, next []byte, unpacked bool) Patch {
	f.t.Helper()
	data, err := delta.Make(old, next, unpacked)
	if err != nil {
		f.t.Fatal(err)
	}
	a := f.artifact("patch", "", data)
	sum := sha256.Sum256(old)
	return Patch{From: from, FromSHA256: hex.EncodeToString(sum[:]), Kind: delta.Kind, URL: a.URL, Size: a.Size, SHA256: a.SHA256}
}

// checkCache checks that the cache has the download of u and nothing else.
func checkCache(t *testing.T, u *Update) {
	t.Helper()
	ents, err := os.ReadDir(filepath.Dir(u.file))
	if err != nil || len(ents) != 1 || ents[0].Name() != u.Artifact.SHA256 {
		t.Errorf("the cache has %v, %v", ents, err)
	}
}

// Each format that updates itself makes the artifact from a patch and what is
// installed, and does not download it.
func TestDownloadPatch(t *testing.T) {
	code := noise(1, 50000)
	for _, tc := range []struct {
		format  string
		install func(t *testing.T) (old, next []byte)
	}{
		{"appimage", func(t *testing.T) (old, next []byte) {
			appImage(t, "v1"+code)
			return []byte("v1" + code), []byte("v2" + code)
		}},
		{"zip", func(t *testing.T) (old, next []byte) {
			dir := tempDir(t)
			files := map[string]string{MarkerName: marker("1.0.0", "notes.exe", MarkerName), "notes.exe": "v1" + code}
			writeFiles(t, dir, files)
			writeFiles(t, dir, map[string]string{"data.txt": "the user's"})
			useEnv(t, env("windows", filepath.Join(dir, "notes.exe"), nil))
			return zipOfFiles(t, map[string]string{"Notes/" + MarkerName: files[MarkerName], "Notes/notes.exe": files["notes.exe"]}),
				zipOfFiles(t, map[string]string{"Notes/" + MarkerName: marker("1.1.0", "notes.exe", MarkerName), "Notes/notes.exe": "v2" + code})
		}},
		{"app", func(t *testing.T) (old, next []byte) {
			dir := tempDir(t)
			// The user gave it another name.
			writeFiles(t, dir, map[string]string{"My notes.app/Contents/MacOS/notes": "v1" + code, "My notes.app/Contents/Info.plist": "one"})
			useEnv(t, env("darwin", filepath.Join(dir, "My notes.app", "Contents", "MacOS", "notes"), nil))
			return zipOfFiles(t, map[string]string{"Notes.app/Contents/MacOS/notes": "v1" + code, "Notes.app/Contents/Info.plist": "one"}),
				zipOfFiles(t, map[string]string{"Notes.app/Contents/MacOS/notes": "v2" + code, "Notes.app/Contents/Info.plist": "two"})
		}},
	} {
		t.Run(tc.format, func(t *testing.T) {
			f := newFixture(t, "1.0.0")
			old, next := tc.install(t)
			a := f.artifact("full", tc.format, next)
			p := f.patch("1.0.0", old, next, tc.format != "appimage")
			other := p
			other.From, other.FromSHA256 = "0.9.0", strings.Repeat("0", 64)
			unknown := p
			unknown.Kind = "future-delta-v9"
			a.Patches = []Patch{unknown, other, p}
			f.publish(manifest(release("1.1.0", a)))
			var last [2]int64
			u, err := Check(context.Background(), f.config())
			if err != nil {
				t.Fatal(err)
			}
			if err := u.Download(context.Background(), func(done, total int64) { last = [2]int64{done, total} }); err != nil {
				t.Fatal(err)
			}
			if got := f.requests(); slices.Contains(got, "GET /files/full") || !slices.Contains(got, "GET /files/patch") {
				t.Errorf("requests %v", got)
			}
			if last != [2]int64{p.Size, p.Size} {
				t.Errorf("the progress ends at %v, and the patch has %d bytes", last, p.Size)
			}
			if readFile(t, u.file) != string(next) {
				t.Error("the patch made another file")
			}
			checkCache(t, u)
			if err := u.Apply(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// When a patch cannot be used the artifact is downloaded.
func TestDownloadPatchFallsBack(t *testing.T) {
	code := noise(2, 50000)
	old, next := []byte("v1"+code), []byte("v2"+code)
	for _, tc := range []struct {
		name  string
		fetch bool // the patch is requested
		edit  func(f *fixture, installed string, p *Patch)
	}{
		{"another install", false, func(f *fixture, installed string, p *Patch) { os.WriteFile(installed, []byte("altered"), 0o755) }},
		{"of another size", true, func(f *fixture, _ string, p *Patch) { p.Size-- }},
		{"half the artifact", false, func(f *fixture, _ string, p *Patch) { p.Size = int64(len(next)) / 2 }},
		{"a hash that is a path", false, func(f *fixture, _ string, p *Patch) { p.SHA256 = strings.Repeat("../", 21) + "x" }},
		{"missing", true, func(f *fixture, _ string, p *Patch) { p.URL = "files/none" }},
		{"of another scheme", false, func(f *fixture, _ string, p *Patch) { p.URL = "file:///etc/passwd" }},
		{"altered", true, func(f *fixture, _ string, p *Patch) { f.put("/files/patch", bytes.Repeat([]byte("x"), int(p.Size))) }},
		{"not a patch", true, func(f *fixture, _ string, p *Patch) {
			a := f.artifact("patch", "", []byte("signed, and not a patch"))
			p.Size, p.SHA256 = a.Size, a.SHA256
		}},
		{"of another artifact", true, func(f *fixture, _ string, p *Patch) { *p = f.patch("1.0.0", old, []byte("v3"+code), false) }},
		{"of a longer artifact", true, func(f *fixture, _ string, p *Patch) { *p = f.patch("1.0.0", old, []byte("v2"+code+"."), false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, "1.0.0")
			installed := appImage(t, string(old))
			a := f.artifact("full", "appimage", next)
			p := f.patch("1.0.0", old, next, false)
			tc.edit(f, installed, &p)
			a.Patches = []Patch{p}
			f.publish(manifest(release("1.1.0", a)))
			u := download(t, f)
			got := f.requests()[2:]
			if want := map[bool]int{false: 1, true: 2}[tc.fetch]; len(got) != want || got[want-1] != "GET /files/full" {
				t.Errorf("requests %v", got)
			}
			if readFile(t, u.file) != string(next) {
				t.Error("the download is not the artifact")
			}
			if tc.name != "missing" { // whose empty part is left, as that of any download
				checkCache(t, u)
			}
		})
	}
}

// A download that is cancelled while a patch arrives does not start the
// artifact's, and the next one goes on.
func TestDownloadPatchCancelled(t *testing.T) {
	f := newFixture(t, "1.0.0")
	code := noise(3, 50000)
	old, next := []byte("v1"+code), []byte("v2"+code)
	appImage(t, string(old))
	a := f.artifact("full", "appimage", next)
	a.Patches = []Patch{f.patch("1.0.0", old, next, false)}
	f.publish(manifest(release("1.1.0", a)))
	u, err := Check(context.Background(), f.config())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := u.Download(ctx, func(done, _ int64) { cancel() }); err == nil {
		t.Fatal("a cancelled download ended well")
	}
	if err := u.Download(context.Background(), nil); err != nil || readFile(t, u.file) != string(next) {
		t.Errorf("the next one: %v", err)
	}
	if got := f.requests(); slices.Contains(got, "GET /files/full") {
		t.Errorf("requests %v", got)
	}
}
