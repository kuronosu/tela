package main

import (
	"bytes"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestNotesPackage packages examples/notes for this system, as its
// developer does: CI runs it on the three.
func TestNotesPackage(t *testing.T) {
	skipShort(t)
	out := t.TempDir()
	// notes is a module of its own (ADR-298): tela runs inside it.
	t.Chdir(filepath.Join(repoRoot(t), "examples", "notes"))
	got := packedArtifacts(t, runtime.GOOS, out, ".")
	want := map[string]string{
		"darwin":  "darwin/amd64/app notes-1.1.0-darwin-amd64.zip",
		"linux":   "linux/amd64/appimage notes-1.1.0-linux-amd64.AppImage\nlinux/amd64/deb notes-1.1.0-linux-amd64.deb",
		"windows": "windows/amd64/msix notes-1.1.0-windows-amd64.msix\nwindows/amd64/zip notes-1.1.0-windows-amd64.zip",
	}[runtime.GOOS]
	if got != want {
		t.Errorf("the artifacts:\n%s\nwant\n%s", got, want)
	}
}

// TestPackageThreeSystems packages an app for the three systems from one
// command, and makes the update manifest from the whole output folder:
// every package is an artifact, the rest (the macOS entitlements, the
// .appinstaller files) is skipped.
func TestPackageThreeSystems(t *testing.T) {
	skipShort(t)
	t.Chdir(packagingModule(t, map[string]string{"notes/main.go": packageAppSource, "notes/icon.svg": packageIcon}))
	got := packedArtifacts(t, "linux,windows,darwin", t.TempDir(), "./notes")
	want := `darwin/amd64/app notes-1.1.0-darwin-amd64.zip
linux/amd64/appimage notes-1.1.0-linux-amd64.AppImage
linux/amd64/deb notes-1.1.0-linux-amd64.deb
windows/amd64/msix notes-1.1.0-windows-amd64.msix
windows/amd64/zip notes-1.1.0-windows-amd64.zip`
	if got != want {
		t.Errorf("the artifacts:\n%s\nwant\n%s", got, want)
	}
}

// packedArtifacts packages pkg for the systems into the folder out, makes the
// manifest over every file there, and returns the artifacts it lists.
func packedArtifacts(t *testing.T, systems, out, pkg string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run([]string{"package", "-os", systems, "-arch", "amd64", "-version", "1.1.0",
		"-appinstaller-url", "https://example.com/notes", "-o", out, pkg}, &stdout, &stderr); code != 0 {
		t.Fatalf("tela package: %d\n%s%s", code, stdout.String(), stderr.String())
	}
	if strings.Contains(stderr.String(), "no icon") {
		t.Errorf("notes has no icon:\n%s", stderr.String())
	}
	t.Chdir(out)
	files, _ := filepath.Glob("*")
	id := "dev.telaui.notes"
	if pkg != "." {
		id = "dev.example.Notes"
	}
	code, log := telaIn(t, out, append([]string{"update", "manifest", "-app-id", id, "-version", "1.1.0"}, files...)...)
	if code != 0 {
		t.Fatalf("tela update manifest over the folder: %d\n%s", code, log)
	}
	for system, s := range map[string]string{"darwin": "skipped notes.entitlements", "windows": "skipped notes-windows-amd64.appinstaller"} {
		if strings.Contains(systems, system) && !strings.Contains(log, s) {
			t.Errorf("tela update manifest does not say %q:\n%s", s, log)
		}
	}
	m := readManifest(t, filepath.Join(out, "manifest.json"))
	var got []string
	for _, a := range m.Channels["stable"][0].Artifacts {
		got = append(got, a.OS+"/"+a.Arch+"/"+a.Format+" "+a.URL)
	}
	return strings.Join(got, "\n")
}
