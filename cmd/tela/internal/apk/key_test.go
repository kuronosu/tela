package apk

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDebugKey(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "a", "tela")
	path := filepath.Join(folder, "android-debug.pem")
	key, err := DebugKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if bits := key.Signer.Public().(*rsa.PublicKey).N.BitLen(); bits != 2048 {
		t.Errorf("a key of %d bits", bits)
	}
	if err := key.Cert.CheckSignature(key.Cert.SignatureAlgorithm, key.Cert.RawTBSCertificate, key.Cert.Signature); err != nil {
		t.Errorf("the certificate does not sign itself: %v", err)
	}
	// Windows has no such permissions.
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{path: 0o600, folder: 0o700} {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("%s has mode %o, want %o", p, got, want)
			}
		}
	}
	left, err := os.ReadDir(folder)
	if err != nil || len(left) != 1 {
		t.Errorf("in the folder: %v (%v)", left, err)
	}

	again, err := DebugKey(path)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Cert.Equal(key.Cert) {
		t.Error("another key the second time")
	}
	// A key that another build made meanwhile stays.
	if err := create(path, []byte("mine")); err != nil {
		t.Fatal(err)
	}
	if third, err := DebugKey(path); err != nil || !third.Cert.Equal(key.Cert) {
		t.Errorf("create replaced the key (%v)", err)
	}

	if err := os.WriteFile(path, []byte("broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := DebugKey(path); err == nil || !strings.Contains(err.Error(), "delete the file") {
		t.Errorf("a broken key: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "broken" {
		t.Error("a broken key was replaced")
	}
}

func TestReadKey(t *testing.T) {
	rsaPriv := rsaKey(t).Signer.(*rsa.PrivateKey)
	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block := func(typ string, der []byte) string {
		return string(pem.EncodeToMemory(&pem.Block{Type: typ, Bytes: der}))
	}
	cert := func(priv crypto.Signer) string {
		return block("CERTIFICATE", selfSigned(t, priv, priv.Public()).Raw)
	}
	pkcs8 := func(priv any) string {
		der, err := x509.MarshalPKCS8PrivateKey(priv)
		if err != nil {
			t.Fatal(err)
		}
		return block("PRIVATE KEY", der)
	}
	sec1, err := x509.MarshalECPrivateKey(ecPriv)
	if err != nil {
		t.Fatal(err)
	}
	pkcs1 := block("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(rsaPriv))
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, data, want string // want is empty when it is read
	}{
		{"PKCS#8 RSA", pkcs8(rsaPriv) + cert(rsaPriv), ""},
		{"PKCS#8 ECDSA", pkcs8(ecPriv) + cert(ecPriv), ""},
		{"PKCS#1, certificate first", cert(rsaPriv) + pkcs1, ""},
		{"SEC1 with its parameters", block("EC PARAMETERS", []byte{6, 0}) + block("EC PRIVATE KEY", sec1) + cert(ecPriv), ""},
		{"a chain", pkcs1 + cert(ecPriv) + cert(rsaPriv), ""},
		{"not PEM", "\xfe\xed\xfe\xed", "keytool -importkeystore"},
		{"no key", cert(rsaPriv), "no private key"},
		{"no certificate", pkcs1, "no certificate; add"},
		{"another's certificate", pkcs1 + cert(ecPriv), "no certificate of its private key"},
		{"two keys", pkcs1 + pkcs1 + cert(rsaPriv), "two private keys"},
		{"encrypted", block("ENCRYPTED PRIVATE KEY", []byte{1}) + cert(rsaPriv), "openssl pkey"},
		{"bad key", block("PRIVATE KEY", []byte{1}) + cert(rsaPriv), "cannot be used"},
		{"bad certificate", pkcs1 + block("CERTIFICATE", []byte{1}), "certificate that cannot be read"},
		{"P-384", pkcs8(p384) + cert(p384), "use P-256"},
		{"Ed25519", pkcs8(edPriv) + cert(edPriv), "ECDSA P-256"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "signing.pem")
			if err := os.WriteFile(path, []byte(tc.data), 0o600); err != nil {
				t.Fatal(err)
			}
			key, err := ReadKey(path)
			switch {
			case tc.want != "":
				if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), path) {
					t.Errorf("error %v, want one with %q and the path", err, tc.want)
				}
			case err != nil:
				t.Fatal(err)
			default:
				if _, _, err := verifyV2(write(t, testApp(t), key)); err != nil {
					t.Error(err)
				}
			}
		})
	}

	if _, err := ReadKey(filepath.Join(t.TempDir(), "none.pem")); err == nil {
		t.Error("read a file that is not there")
	}
}

func TestWrongKey(t *testing.T) {
	app := testApp(t)
	for name, tc := range map[string]struct {
		key  *Key
		want string
	}{
		"empty":   {&Key{}, "DebugKey or ReadKey"},
		"another": {&Key{Signer: ecdsaKey(t).Signer, Cert: ecdsaKey(t).Cert}, "not the one of the private key"},
	} {
		err := Write(filepath.Join(t.TempDir(), "app.apk"), app, tc.key)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want one with %q", name, err, tc.want)
		}
	}
}
