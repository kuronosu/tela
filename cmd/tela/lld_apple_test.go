package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAppleImports(t *testing.T) {
	dir := t.TempDir()
	src := `package p

//go:cgo_import_dynamic libc_open open "/usr/lib/libSystem.B.dylib"
//go:cgo_import_dynamic x509_SecItem SecItem "/System/Library/Frameworks/Security.framework/Versions/A/Security"
//go:cgo_import_dynamic linux_open lopen "libc.so.6"
//go:cgo_import_dynamic _ _ "/usr/lib/libobjc.A.dylib"
`
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := appleImports([]string{dir, filepath.Join(dir, "none")})
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"open": libSystem, "SecItem": "/System/Library/Frameworks/Security.framework/Security", "lopen": "",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
}
