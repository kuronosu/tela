//go:build ignore

// gen compiles the Java sources of the shim into classes.dex, with the javac
// and d8 lines of build.sh, and writes the hash of the sources beside it. Run
// it with go generate. It takes the SDK from ANDROID_HOME, or from
// ~/Android/Sdk.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/kuronosu/tela/internal/platform/android/shim"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
}

func run() error {
	sdk := os.Getenv("ANDROID_HOME")
	if sdk == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		sdk = filepath.Join(home, "Android", "Sdk")
	}
	d8 := filepath.Join(sdk, "build-tools", "36.0.0", "d8")
	if runtime.GOOS == "windows" {
		d8 += ".bat"
	}
	jar := filepath.Join(sdk, "platforms", "android-36", "android.jar")
	work, err := os.MkdirTemp("", "tela-shim-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	sources, err := filepath.Glob(filepath.Join("dev", "telaui", "*.java"))
	if err != nil {
		return err
	}
	classes := filepath.Join(work, "classes")
	javac := []string{"-nowarn", "-source", "11", "-target", "11", "-Xlint:-options", "-classpath", jar, "-d", classes}
	if err := command("javac", append(javac, sources...)...); err != nil {
		return err
	}
	compiled, err := filepath.Glob(filepath.Join(classes, "dev", "telaui", "*.class"))
	if err != nil {
		return err
	}
	if err := command(d8, append([]string{"--min-api", "31", "--lib", jar, "--output", work}, compiled...)...); err != nil {
		return err
	}
	dex, err := os.ReadFile(filepath.Join(work, "classes.dex"))
	if err != nil {
		return err
	}
	if err := os.WriteFile("classes.dex", dex, 0o644); err != nil {
		return err
	}
	hash, err := shim.SourcesHash(os.DirFS("."))
	if err != nil {
		return err
	}
	return os.WriteFile("sources.sha256", []byte(hash+"\n"), 0o644)
}

func command(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	return nil
}
