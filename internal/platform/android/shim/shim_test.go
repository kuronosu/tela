package shim

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// TestDexIsOfTheSources fails when a Java source changed and classes.dex was
// not made again.
func TestDexIsOfTheSources(t *testing.T) {
	want, err := os.ReadFile("sources.sha256")
	if err != nil {
		t.Fatal(err)
	}
	got, err := SourcesHash(os.DirFS("."))
	if err != nil {
		t.Fatal(err)
	}
	if got != strings.TrimSpace(string(want)) {
		t.Errorf("the Java sources in dev/telaui changed and classes.dex was not made again; run: go generate ./internal/platform/android/shim")
	}
	if !bytes.HasPrefix(Dex(), []byte("dex\n")) {
		t.Errorf("classes.dex is not a DEX file")
	}
}

// TestBuildScriptNamesTheSamePurego: the patch is for one version.
func TestBuildScriptNamesTheSamePurego(t *testing.T) {
	script, err := os.ReadFile("../build.sh")
	if os.IsNotExist(err) {
		return // the script goes once tela build replaces it (ADR-420)
	}
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(script), "version="+PuregoVersion+"\n") {
		t.Errorf("build.sh does not take purego %s, the version of PuregoVersion", PuregoVersion)
	}
}
