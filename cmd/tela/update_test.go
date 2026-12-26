package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/delta"
	"github.com/kuronosu/tela/update"
)

// tela runs the command line in dir and returns its exit status and
// output.
func telaIn(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	t.Chdir(dir)
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String() + errb.String()
}

var publicKeyRE = regexp.MustCompile(`"(ed25519:[A-Za-z0-9+/=]+)"`)

func keygen(t *testing.T, dir, name string) update.PublicKey {
	t.Helper()
	code, out := telaIn(t, dir, "update", "keygen", "-o", name)
	if code != 0 {
		t.Fatalf("keygen: %d %s", code, out)
	}
	m := publicKeyRE.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("keygen printed no public key:\n%s", out)
	}
	k := update.PublicKey(m[1])
	if _, err := k.Key(); err != nil || !strings.Contains(out, "key ID "+k.ID()) {
		t.Fatalf("keygen printed %q (%v):\n%s", k, err, out)
	}
	return k
}

func TestUpdateKeygen(t *testing.T) {
	dir := t.TempDir()
	keygen(t, dir, "a.key")
	if st, err := os.Stat(filepath.Join(dir, "a.key")); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("key file %v, %v; want mode 0600", st.Mode(), err)
	}
	if code, out := telaIn(t, dir, "update", "keygen", "-o", "a.key"); code != 1 || !strings.Contains(out, "exists") {
		t.Errorf("overwriting a key: %d %s", code, out)
	}
}

func TestUpdateManifestAndSign(t *testing.T) {
	dir := t.TempDir()
	pub := keygen(t, dir, "old.key")
	pub2 := keygen(t, dir, "new.key")
	writeFile(t, filepath.Join(dir, "dist", "notes-1.2.0-linux-amd64.AppImage"), "appimage")
	writeFile(t, filepath.Join(dir, "dist", "notes-1.2.0-windows-arm64.zip"), "zip")
	writeFile(t, filepath.Join(dir, "dist", "notes-1.2.0-darwin-arm64.zip"), "bundle")
	writeFile(t, filepath.Join(dir, "dist", "raw.bin"), "raw")

	code, out := telaIn(t, dir, "update", "manifest", "-m", "dist/manifest.json", "-app-id", "com.example.notes",
		"-version", "v1.2.0", "-rollout", "0.25", "-activation", "app", "-notes", "Faster.", "-expires", "30d",
		"dist/notes-1.2.0-linux-amd64.AppImage", "dist/notes-1.2.0-windows-arm64.zip")
	if code != 0 {
		t.Fatalf("manifest: %d %s", code, out)
	}
	m := readManifest(t, filepath.Join(dir, "dist", "manifest.json"))
	r := m.Channels["stable"][0]
	if m.AppID != "com.example.notes" || r.Version != "1.2.0" || *r.Rollout != 0.25 || r.Activation != update.ActivateByApp || r.Notes != "Faster." || len(r.Artifacts) != 2 {
		t.Fatalf("manifest %+v, release %+v", m, r)
	}
	if d := m.Expires.Sub(m.Published); d != 30*24*time.Hour {
		t.Errorf("valid for %v, want 30 days", d)
	}
	a := r.Artifacts[1]
	if a.OS != "windows" || a.Arch != "arm64" || a.Format != "zip" || a.Size != 3 || a.URL != "notes-1.2.0-windows-arm64.zip" ||
		a.SHA256 != "4a70fe9aa6436e02c2dea340fbd1e352e4ef2d8ce6ca52ad25d4b95471fc8bf2" {
		t.Errorf("artifact %+v", a)
	}

	// A second run adds files and keeps the release's other fields.
	code, out = telaIn(t, dir, "update", "manifest", "-m", "dist/manifest.json", "-version", "1.2.0", "-base-url", "https://cdn.example.com/notes/",
		"dist/notes-1.2.0-darwin-arm64.zip", "dist/raw.bin=linux/riscv64/appimage", "dist/notes-1.2.0-linux-amd64.AppImage")
	if code != 0 {
		t.Fatalf("second manifest run: %d %s", code, out)
	}
	m = readManifest(t, filepath.Join(dir, "dist", "manifest.json"))
	r = m.Channels["stable"][0]
	if len(m.Channels["stable"]) != 1 || *r.Rollout != 0.25 || r.Notes != "Faster." || len(r.Artifacts) != 4 {
		t.Fatalf("after the second run: %+v", r)
	}
	formats := map[string]string{}
	for _, a := range r.Artifacts {
		formats[a.OS+"/"+a.Arch] = a.Format + " " + a.URL
	}
	if formats["darwin/arm64"] != "app https://cdn.example.com/notes/notes-1.2.0-darwin-arm64.zip" || formats["linux/riscv64"] != "appimage https://cdn.example.com/notes/raw.bin" ||
		formats["linux/amd64"] != "appimage https://cdn.example.com/notes/notes-1.2.0-linux-amd64.AppImage" {
		t.Errorf("artifacts %v", formats)
	}
	if !strings.Contains(out, "Sign it") {
		t.Errorf("no hint to sign:\n%s", out)
	}

	// Signed by both keys, either verifies.
	code, out = telaIn(t, dir, "update", "sign", "-key", "old.key", "-key", "new.key", "dist/manifest.json")
	if code != 0 {
		t.Fatalf("sign: %d %s", code, out)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "dist", "manifest.json"))
	sig, _ := os.ReadFile(filepath.Join(dir, "dist", "manifest.json.sig"))
	for _, k := range []update.PublicKey{pub, pub2} {
		if err := update.Verify(data, sig, []update.PublicKey{k}); err != nil {
			t.Errorf("key %s: %v", k.ID(), err)
		}
	}

	// Extending without a release refreshes the times only.
	before := m.Published
	code, out = telaIn(t, dir, "update", "manifest", "-m", "dist/manifest.json", "-key", "new.key")
	if code != 0 || !strings.Contains(out, "no longer matches") && !strings.Contains(out, "Signed") {
		t.Fatalf("extend: %d %s", code, out)
	}
	m = readManifest(t, filepath.Join(dir, "dist", "manifest.json"))
	if m.Published.Before(before) || len(m.Channels["stable"][0].Artifacts) != 4 {
		t.Errorf("extend: published %v (was %v)", m.Published, before)
	}
	data, _ = os.ReadFile(filepath.Join(dir, "dist", "manifest.json"))
	sig, _ = os.ReadFile(filepath.Join(dir, "dist", "manifest.json.sig"))
	if err := update.Verify(data, sig, []update.PublicKey{pub2}); err != nil {
		t.Errorf("-key on manifest did not sign it: %v", err)
	}
}

// TestUpdateManifestKeepsUnknown rewrites a manifest that has fields of a later
// version everywhere.
func TestUpdateManifestKeepsUnknown(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "manifest.json")
	for _, n := range []string{"notes-1.2.0-linux-amd64.AppImage", "notes-1.2.0-windows-amd64.zip", "notes-1.3.0-linux-amd64.AppImage"} {
		writeFile(t, filepath.Join(dir, n), n)
	}
	run := func(args ...string) string {
		t.Helper()
		if code, out := telaIn(t, dir, append([]string{"update", "manifest"}, args...)...); code != 0 {
			t.Fatalf("manifest %q: %d %s", args, code, out)
		}
		return readFileString(t, path)
	}
	run("-app-id", "a.b", "-version", "1.2.0", "-end-of-support", "1.0.0", "-notes", "a <b> & c", "notes-1.2.0-linux-amd64.AppImage", "notes-1.2.0-windows-amd64.zip")

	// Without any, the bytes are those of Encode.
	data, err := readManifest(t, path).Encode()
	if err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, path); got != string(data) {
		t.Errorf("the manifest is not as Encode writes it:\n%s\nwant\n%s", got, data)
	}

	s := string(data)
	for _, r := range []struct{ old, new string }{
		{`"schema": 1,`, `"schema": 1, "x-top": {"b": 1.50, "a": "<&>"}, "AppName": "Notes",`},
		{`"below": "1.0.0"`, `"below": "1.0.0", "x-eos": true`},
		{`"notes": "a`, `"x-release": [1, 2], "notes": "a`},
		{`"os": "linux",`, `"x-linux": 12345678901234567890, "os": "linux", "patches": [{"from": "1.1.0", "fromSha256": "", "kind": "k", "url": "p", "size": 1, "sha256": "ab", "x-patch": 0}],`},
		{`"os": "windows",`, `"x-windows": 1, "os": "windows",`},
	} {
		if strings.Count(s, r.old) != 1 {
			t.Fatalf("%q is not once in\n%s", r.old, s)
		}
		s = strings.Replace(s, r.old, r.new, 1)
	}
	writeFile(t, path, s)
	all := []string{`"x-top": {`, `"b": 1.50,`, `"a": "<&>"`, `"AppName": "Notes"`, `"x-eos": true`, `"x-release": [`, `"x-linux": 12345678901234567890`, `"x-patch": 0`, `"x-windows": 1`}
	want := func(step, got string, gone ...string) {
		t.Helper()
		for _, f := range all {
			if n := strings.Count(got, f); n > 1 || (n == 0) != slices.Contains(gone, f) {
				t.Errorf("%s: %s is there %d times; gone should be %q\n%s", step, f, n, gone, got)
			}
		}
		if readManifest(t, path).AppID != "a.b" {
			t.Errorf("%s: the app ID is lost", step)
		}
	}
	want("extended", run())
	want("a release added, listed first", run("-version", "1.3.0", "notes-1.3.0-linux-amd64.AppImage"))
	if rs := readManifest(t, path).Channels["stable"]; len(rs) != 2 || rs[0].Version != "1.3.0" {
		t.Errorf("the releases: %+v", rs)
	}
	want("the same file again", run("-version", "1.2.0", "notes-1.2.0-linux-amd64.AppImage"))
	writeFile(t, filepath.Join(dir, "notes-1.2.0-windows-amd64.zip"), "another")
	want("another file", run("-version", "1.2.0", "notes-1.2.0-windows-amd64.zip"), `"x-windows": 1`)
	want("another end of support", run("-end-of-support", "1.1.0"), `"x-windows": 1`, `"x-eos": true`)
}

// TestUpdateManifestFolder: the files may be a whole folder of tela
// package's outputs; what is not a package of the release is skipped and
// said.
func TestUpdateManifestFolder(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"notes-1.2.0-linux-amd64.AppImage", "notes-1.1.0-linux-amd64.AppImage", "notes.entitlements",
		"notes-windows-amd64.appinstaller", "notes-1.2.0-linux-amd64.AppImage.asc", "notes-1.2.0-linux-amd64-flatpak/files/x", "manifest.json.sig"} {
		writeFile(t, filepath.Join(dir, "dist", filepath.FromSlash(n)), "x")
	}
	t.Chdir(dir)
	files, _ := filepath.Glob(filepath.Join("dist", "*"))
	code, out := telaIn(t, dir, append([]string{"update", "manifest", "-m", "dist/manifest.json", "-app-id", "a.b", "-version", "1.2.0"}, files...)...)
	if code != 0 {
		t.Fatalf("manifest: %d %s", code, out)
	}
	for _, s := range []string{
		"notes-1.1.0-linux-amd64.AppImage: not version 1.2.0", "notes.entitlements: not a package", "notes-windows-amd64.appinstaller: not a package",
		"notes-1.2.0-linux-amd64.AppImage.asc: not a package", "notes-1.2.0-linux-amd64-flatpak: a folder", "manifest.json.sig: not a package", "with 1 files",
	} {
		if !strings.Contains(out, s) {
			t.Errorf("the output lacks %q:\n%s", s, out)
		}
	}
	if r := readManifest(t, filepath.Join(dir, "dist", "manifest.json")).Channels["stable"][0]; len(r.Artifacts) != 1 || r.Artifacts[0].URL != "notes-1.2.0-linux-amd64.AppImage" {
		t.Errorf("the artifacts: %+v", r.Artifacts)
	}
}

// TestUpdateManifestPatches makes patches from the last versions whose files are
// still there, for the formats that update themselves.
func TestUpdateManifestPatches(t *testing.T) {
	dir := t.TempDir()
	r := rand.New(rand.NewPCG(1, 1))
	noise := make([]byte, 40000)
	for i := range noise {
		noise[i] = byte(r.Uint32())
	}
	code := string(noise)
	names := map[string]string{}
	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0", "1.3.0", "1.4.0"} {
		names[v] = "notes-" + v + "-linux-amd64.AppImage"
		writeFile(t, filepath.Join(dir, "dist", names[v]), v+code)
		writeFile(t, filepath.Join(dir, "dist", "notes-"+v+"-linux-amd64.deb"), v+code)
	}
	manifest := func(v string, more ...string) string {
		t.Helper()
		status, out := telaIn(t, dir, append([]string{"update", "manifest", "-m", "dist/manifest.json", "-app-id", "a.b", "-version", v,
			"-base-url", "https://cdn.example.com/a b", "dist/" + names[v], "dist/notes-" + v + "-linux-amd64.deb"}, more...)...)
		if status != 0 {
			t.Fatalf("manifest: %d %s", status, out)
		}
		return out
	}
	for _, v := range []string{"1.4.0", "1.0.0", "1.1.0", "1.2.0"} { // a later one is there already
		manifest(v)
	}
	writeFile(t, filepath.Join(dir, "dist", names["1.1.0"]), "another build")
	out := manifest("1.3.0", "-patches", "2")
	if !strings.Contains(out, "no patch from 1.1.0 for "+names["1.3.0"]) || strings.Contains(out, "1.0.0") || strings.Contains(out, ".deb.from") {
		t.Errorf("the output:\n%s", out)
	}
	artifacts := func() []update.Artifact {
		m := readManifest(t, filepath.Join(dir, "dist", "manifest.json"))
		return m.Channels["stable"][1].Artifacts // after 1.4.0
	}
	as := artifacts()
	if len(as) != 2 || len(as[0].Patches) != 1 || len(as[1].Patches) != 0 {
		t.Fatalf("the artifacts: %+v", as)
	}
	p, name := as[0].Patches[0], names["1.3.0"]+".from-1.2.0.patch"
	data := readFileBytes(t, filepath.Join(dir, "dist", name))
	sum := sha256.Sum256(data)
	if p.From != "1.2.0" || p.Kind != delta.Kind || p.URL != "https://cdn.example.com/a%20b/"+name || p.Size != int64(len(data)) || p.SHA256 != hex.EncodeToString(sum[:]) || p.Size > 1000 {
		t.Errorf("the patch: %+v", p)
	}
	old := readFileBytes(t, filepath.Join(dir, "dist", names["1.2.0"]))
	if sum := sha256.Sum256(old); p.FromSHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("the patch is from %s", p.FromSHA256)
	}
	// A run without -patches keeps them, and the folder's may be given whole.
	if out := manifest("1.3.0", "dist/"+name); !strings.Contains(out, name+": not a package") || len(artifacts()[0].Patches) != 1 {
		t.Errorf("a second run: %+v\n%s", artifacts()[0], out)
	}
}

func TestUpdateUsageErrors(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "notes-1.2.0-plan9-amd64.zip"), "x")
	writeFile(t, filepath.Join(dir, "notes-1.3.0-linux-amd64.AppImage"), "x")
	writeFile(t, filepath.Join(dir, "release.zip"), "x")
	for _, args := range [][]string{
		{"update"},
		{"update", "frobnicate"},
		{"update", "manifest", "-version", "1.2.0"},                                                       // no app ID
		{"update", "manifest", "-app-id", "a.b", "-version", "1.2"},                                       // not semver
		{"update", "manifest", "-app-id", "a.b", "-version", "1.2.0", "-rollout", "2"},                    // rollout
		{"update", "manifest", "-app-id", "a.b", "-version", "1.2.0", "-activation", "later"},             // activation
		{"update", "manifest", "-app-id", "a.b", "-version", "1.2.0", "notes-1.2.0-plan9-amd64.zip"},      // OS
		{"update", "manifest", "-app-id", "a.b", "-version", "1.2.0", "notes-1.3.0-linux-amd64.AppImage"}, // version
		{"update", "manifest", "-app-id", "a.b", "-version", "1.2.0", "release.zip"},                      // no target in the name
		{"update", "manifest", "-app-id", "a.b", "-expires", "soon"},
		{"update", "manifest", "-app-id", "a.b", "-patches", "-1"},
		{"update", "sign", "manifest.json"}, // no key
	} {
		if code, out := telaIn(t, dir, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2:\n%s", args, code, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
		t.Errorf("a failed run wrote the manifest")
	}
	for _, topic := range []string{"keygen", "sign", "manifest"} {
		if code, out := telaIn(t, dir, "help", "update", topic); code != 0 || !strings.Contains(out, "tela update "+topic) {
			t.Errorf("help update %s: %d %s", topic, code, out)
		}
	}
}

// sign refuses manifests that a client would refuse.
func TestUpdateSignChecks(t *testing.T) {
	dir := t.TempDir()
	keygen(t, dir, "k.key")
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for name, doc := range map[string]string{
		"expired":   `{"schema":1,"appID":"a.b","published":"` + past + `","expires":"` + past + `","channels":{}}`,
		"schema 2":  `{"schema":2,"appID":"a.b","published":"` + past + `","expires":"2999-01-01T00:00:00Z"}`,
		"no app ID": `{"schema":1,"published":"` + past + `","expires":"2999-01-01T00:00:00Z"}`,
		"not JSON":  `schema: 1`,
	} {
		writeFile(t, filepath.Join(dir, "m.json"), doc)
		if code, out := telaIn(t, dir, "update", "sign", "-key", "k.key", "m.json"); code != 1 {
			t.Errorf("%s: exit %d:\n%s", name, code, out)
		}
	}
}

func readManifest(t *testing.T, path string) *update.Manifest {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m update.Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
