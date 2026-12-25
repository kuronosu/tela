package apk

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Key signs packages. A phone only updates an app with a package of the key
// that the installed one has.
type Key struct {
	Signer crypto.Signer
	Cert   *x509.Certificate
}

// howToMake is how a user makes a file that ReadKey reads.
const howToMake = "make one with: openssl req -x509 -newkey rsa:2048 -nodes -days 10000 -subj /CN=me -keyout key.pem -out cert.pem && cat key.pem cert.pem > signing.pem"

// DebugKey reads the key at path, a PEM file with a private key and its
// self-signed certificate, or makes it when there is no file there: 0600, in
// folders of 0700.
func DebugKey(path string) (*Key, error) {
	key, err := ReadKey(path)
	if err == nil {
		return key, nil
	}
	// A file that cannot be read is not one to delete.
	if unread := (*fs.PathError)(nil); errors.As(err, &unread) {
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	} else {
		return nil, fmt.Errorf("%w; delete the file for a new debug key (apps signed with the old one then have to be uninstalled)", err)
	}
	data, err := newDebugKey()
	if err != nil {
		return nil, fmt.Errorf("apk: making the debug key: %w", err)
	}
	if err := create(path, data); err != nil {
		return nil, fmt.Errorf("apk: keeping the debug key: %w", err)
	}
	// Another build may have made it first: its key is the one that stays.
	return ReadKey(path)
}

// newDebugKey makes a key and its certificate, as PEM.
func newDebugKey() ([]byte, error) {
	priv, err := rsa.GenerateKey(rand.Reader, minRSABits)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial.Add(serial, big.NewInt(1)),
		Subject:      pkix.Name{CommonName: "Android Debug", Organization: []string{"Android"}, Country: []string{"US"}},
		NotBefore:    now.Add(-24 * time.Hour),
		NotAfter:     now.AddDate(30, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, err
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	return append(data, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})...), nil
}

// create writes a new file at path at once; a file that is already there
// stays.
func create(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".key-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	// A link, unlike a rename, does not replace.
	err = os.Link(f.Name(), path)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return nil
	}
	return os.Rename(f.Name(), path) // no hard links there
}

// ReadKey reads a PEM file of the user with a private key (PKCS#8, PKCS#1 or
// SEC1) and its certificate.
func ReadKey(path string) (*Key, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("apk: the signing key: %w", err)
	}
	fail := func(format string, args ...any) (*Key, error) {
		return nil, fmt.Errorf("apk: the signing key %s "+format, append([]any{path}, args...)...)
	}
	var signer crypto.Signer
	var certs []*x509.Certificate
	blocks := 0
	for {
		var b *pem.Block
		if b, data = pem.Decode(data); b == nil {
			break
		}
		blocks++
		switch {
		case b.Type == "ENCRYPTED PRIVATE KEY" || strings.Contains(b.Headers["Proc-Type"], "ENCRYPTED"):
			return fail("is encrypted; decrypt it with: openssl pkey -in encrypted.pem -out key.pem")
		case b.Type == "CERTIFICATE":
			c, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				return fail("has a certificate that cannot be read: %v", err)
			}
			certs = append(certs, c)
		case strings.HasSuffix(b.Type, "PRIVATE KEY"):
			if signer != nil {
				return fail("has two private keys; keep the one to sign with")
			}
			if signer, err = parsePrivate(b); err != nil {
				return fail("has a private key that cannot be used: %v", err)
			}
		}
	}
	switch {
	case blocks == 0:
		return fail("is not a PEM file; convert a Java keystore with keytool -importkeystore -srckeystore my.jks -destkeystore my.p12 -deststoretype pkcs12, then openssl pkcs12 -nodes -in my.p12 -out signing.pem")
	case signer == nil:
		return fail("has no private key; " + howToMake)
	case len(certs) == 0:
		return fail("has no certificate; add the key's one after it (a \"BEGIN CERTIFICATE\" block), or " + howToMake)
	}
	// A file may carry a chain: the certificate is the one of the key.
	for _, c := range certs {
		if pub, ok := signer.Public().(interface{ Equal(crypto.PublicKey) bool }); ok && pub.Equal(c.PublicKey) {
			key := &Key{Signer: signer, Cert: c}
			if _, err := key.algorithm(); err != nil {
				return nil, fmt.Errorf("%w (%s)", err, path)
			}
			return key, nil
		}
	}
	return fail("has no certificate of its private key; " + howToMake)
}

func parsePrivate(b *pem.Block) (crypto.Signer, error) {
	var key any
	var err error
	switch b.Type {
	case "PRIVATE KEY":
		key, err = x509.ParsePKCS8PrivateKey(b.Bytes)
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(b.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(b.Bytes)
	default:
		return nil, fmt.Errorf("a %q block; use PKCS#8, PKCS#1 or SEC1", b.Type)
	}
	if err != nil {
		return nil, err
	}
	switch k := key.(type) {
	case *rsa.PrivateKey:
		return k, nil
	case *ecdsa.PrivateKey:
		return k, nil
	}
	return nil, fmt.Errorf("a %T; use an RSA or an ECDSA P-256 key", key)
}
