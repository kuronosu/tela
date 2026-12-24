package main

import (
	"archive/zip"
	"bytes"
	"os/exec"
	"strings"
	"testing"
)

// TestPackageWeb packages a site and a server, and the update manifest
// leaves both out.
func TestPackageWeb(t *testing.T) {
	skipShort(t)
	defer func(f func(string) (string, error)) { findBrotli = f }(findBrotli)
	findBrotli = func(string) (string, error) { return "", exec.ErrNotFound }
	cache := t.TempDir()
	defer func(f func() (string, error)) { userCacheDir = f }(userCacheDir)
	userCacheDir = func() (string, error) { return cache, nil }
	dir := bundleModule(t, map[string]string{"webapp/main.go": webApp, "served/app.go": servedApp["app.go"], "served/server.go": servedApp["server.go"]})
	t.Chdir(dir)

	files := func(path string) map[string]uint32 {
		t.Helper()
		z, err := zip.OpenReader(path)
		if err != nil {
			t.Fatal(err)
		}
		defer z.Close()
		m := map[string]uint32{}
		for _, f := range z.File {
			m[f.Name] = uint32(f.Mode().Perm())
		}
		return m
	}
	pack := func(args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"package", "-web"}, args...), &stdout, &stderr); code != 0 {
			t.Fatalf("%v: code %d\n%s", args, code, stderr.String())
		}
	}
	pack("-version", "v1.2.0", "-offline", "./webapp")
	site := files("dist/webapp-1.2.0-js-wasm.zip")
	for _, want := range []string{"index.html", "404.html", "tela-sw.js", "manifest.webmanifest"} {
		if _, ok := site[want]; !ok {
			t.Errorf("the site's zip lacks %s: %v", want, site)
		}
	}

	pack("-version", "1.2.0", "-arch", "arm64", "./served")
	server := files("dist/served-1.2.0-linux-arm64-server.zip")
	if len(server) != 1 || server["served-server"] != 0o755 {
		t.Errorf("the server's zip has %v", server)
	}

	for _, name := range []string{"dist/webapp-1.2.0-js-wasm.zip", "dist/served-1.2.0-linux-arm64-server.zip"} {
		if why, err := notArtifact(name, "1.2.0"); why == "" || err != nil {
			t.Errorf("tela update manifest takes %s (%q, %v)", name, why, err)
		}
	}

	for args, want := range map[string]string{
		"-web -os linux ./webapp":           "a site without one",
		"-web -format zip ./webapp":         "about desktop packages",
		"-web -os js ./served":              "one platform",
		"-offline ./webapp":                 "add -web",
		"-os js -arch wasm ./webapp":        "pass -web",
		"-web -static -arch arm64 ./served": "a site without one",
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"package"}, strings.Fields(args)...), &stdout, &stderr); code == 0 || !strings.Contains(stderr.String(), want) {
			t.Errorf("%s: code %d, want %q in\n%s", args, code, want, stderr.String())
		}
	}
}
