package ipa

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	_ "embed"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Apple's public certificates between that of a developer and the root that
// phones know, from https://www.apple.com/certificateauthority/. Only the G3
// one signs those of iOS apps, for development and for distribution:
// https://developer.apple.com/help/account/certificates/wwdr-intermediate-certificates/
var (
	//go:embed certs/AppleWWDRCAG3.cer
	appleWWDR []byte
	//go:embed certs/AppleIncRootCertificate.cer
	appleRoot []byte
)

// Identity signs: a private key, its certificate and a provisioning profile.
type Identity struct {
	Profile *Profile
	Cert    *x509.Certificate // that of the key, one of the profile's

	signer crypto.Signer
	chain  []*x509.Certificate // Cert, who issued it, and so on to the root
}

// ReadIdentity reads a PEM file with a private key, which may have
// certificates too, and a .mobileprovision. It reads the key's file once, so
// that it can be a pipe.
func ReadIdentity(keyPath, profilePath string) (*Identity, error) {
	key, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("ipa: the signing key: %w", err)
	}
	profile, err := os.ReadFile(profilePath)
	if err != nil {
		return nil, fmt.Errorf("ipa: the provisioning profile: %w", err)
	}
	return NewIdentity(key, profile)
}

// NewIdentity is ReadIdentity with the contents of the files. The key is
// PKCS#8, PKCS#1 or SEC1, not encrypted.
func NewIdentity(keyPEM, profile []byte) (*Identity, error) {
	signer, certs, err := parseKey(keyPEM)
	if err != nil {
		return nil, fmt.Errorf("ipa: the signing key %w", err)
	}
	p, err := ReadProfile(profile)
	if err != nil {
		return nil, err
	}
	id := &Identity{Profile: p, signer: signer}
	public := signer.Public().(interface{ Equal(crypto.PublicKey) bool })
	for _, c := range p.Certificates {
		if !public.Equal(c.PublicKey) {
			continue
		}
		// Of a certificate and its renewal, the one that the user gave,
		// else the one that lasts.
		given := func(c *x509.Certificate) bool { return slices.ContainsFunc(certs, c.Equal) }
		if id.Cert == nil || !given(id.Cert) && (given(c) || c.NotAfter.After(id.Cert.NotAfter)) {
			id.Cert = c
		}
	}
	if id.Cert == nil {
		var names []string
		for _, c := range p.Certificates {
			names = append(names, c.Subject.CommonName)
		}
		return nil, fmt.Errorf("ipa: the key is not that of any certificate of the provisioning profile %q (%s); use the key of one of them, or make a profile with the certificate of your key", p.Name, strings.Join(names, ", "))
	}
	if id.chain, err = chain(id.Cert, certs); err != nil {
		return nil, err
	}
	return id, nil
}

// parseKey reads the private key and the certificates of a PEM file. Its
// errors read after "the signing key", and never have any of it.
func parseKey(data []byte) (crypto.Signer, []*x509.Certificate, error) {
	if len(data) > 0 && data[0] == 0x30 {
		return nil, nil, errors.New("is not PEM; if it is a .p12, convert it with: openssl pkcs12 -legacy -in key.p12 -nodes -out key.pem")
	}
	var signer crypto.Signer
	var certs []*x509.Certificate
	for {
		var b *pem.Block
		if b, data = pem.Decode(data); b == nil {
			break
		}
		switch {
		case b.Type == "ENCRYPTED PRIVATE KEY" || strings.Contains(b.Headers["Proc-Type"], "ENCRYPTED"):
			return nil, nil, errors.New("is encrypted; decrypt it with: openssl pkey -in encrypted.pem -out key.pem")
		case b.Type == "CERTIFICATE":
			c, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				return nil, nil, fmt.Errorf("has a certificate that cannot be read: %w", err)
			}
			certs = append(certs, c)
		case strings.HasSuffix(b.Type, "PRIVATE KEY"):
			if signer != nil {
				return nil, nil, errors.New("has two private keys; keep the one to sign with")
			}
			var err error
			if signer, err = parsePrivate(b); err != nil {
				return nil, nil, fmt.Errorf("cannot be used: %w", err)
			}
		}
	}
	if signer == nil {
		return nil, nil, errors.New("has no private key; it has to be a PEM file with a \"-----BEGIN PRIVATE KEY-----\" part")
	}
	return signer, certs, nil
}

func parsePrivate(b *pem.Block) (crypto.Signer, error) {
	var key any
	var err error
	switch b.Type {
	case "RSA PRIVATE KEY":
		key, err = x509.ParsePKCS1PrivateKey(b.Bytes)
	case "EC PRIVATE KEY":
		key, err = x509.ParseECPrivateKey(b.Bytes)
	default:
		key, err = x509.ParsePKCS8PrivateKey(b.Bytes)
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
	return nil, fmt.Errorf("it is a %T; Apple's certificates are of RSA keys", key)
}

// chain returns the certificates from leaf to its root, out of those of the
// user and Apple's.
func chain(leaf *x509.Certificate, more []*x509.Certificate) ([]*x509.Certificate, error) {
	for _, der := range [][]byte{appleWWDR, appleRoot} {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, fmt.Errorf("ipa: Apple's certificate: %w", err)
		}
		more = append(more, c)
	}
	out := []*x509.Certificate{leaf}
	for c := leaf; !bytes.Equal(c.RawIssuer, c.RawSubject); {
		i := slices.IndexFunc(more, func(up *x509.Certificate) bool {
			// Apple's intermediates share most of their names: the key
			// tells them apart, and then the signature.
			return bytes.Equal(up.RawSubject, c.RawIssuer) &&
				(len(c.AuthorityKeyId) == 0 || bytes.Equal(up.SubjectKeyId, c.AuthorityKeyId)) &&
				c.CheckSignatureFrom(up) == nil && !slices.ContainsFunc(out, up.Equal)
		})
		if i < 0 {
			return nil, fmt.Errorf("ipa: the certificate %q was issued by %q, which Tela does not have; add that certificate and those above it to the PEM file of the key (Apple's are at https://www.apple.com/certificateauthority/)", c.Subject.CommonName, c.Issuer)
		}
		c = more[i]
		out = append(out, c)
	}
	return out, nil
}
