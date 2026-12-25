package apk

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"errors"
	"fmt"
)

// APK Signature Scheme v2
// (https://source.android.com/docs/security/features/apksigning/v2): a block
// between the zip's entries and its central directory, with a signature of
// digests of the rest of the file.
const (
	signingMagic = "APK Sig Block 42"
	schemeV2     = 0x7109871a

	// The signature algorithms: RSASSA-PKCS1-v1_5 and ECDSA, with SHA-256.
	algRSA   = 0x0103
	algECDSA = 0x0201

	// The digests are of chunks of 1 MiB.
	chunkSize   = 1 << 20
	chunkPrefix = 0xa5
	topPrefix   = 0x5a
)

const minRSABits = 2048

// algorithm checks the key and returns the id of its signatures.
func (k *Key) algorithm() (uint32, error) {
	if k.Signer == nil || k.Cert == nil || len(k.Cert.Raw) == 0 {
		return 0, errors.New("apk: the key needs a signer and a parsed certificate; get it from DebugKey or ReadKey")
	}
	pub, ok := k.Signer.Public().(interface{ Equal(crypto.PublicKey) bool })
	if !ok || !pub.Equal(k.Cert.PublicKey) {
		return 0, errors.New("apk: the certificate is not the one of the private key")
	}
	switch p := k.Signer.Public().(type) {
	case *rsa.PublicKey:
		if bits := p.N.BitLen(); bits < minRSABits {
			return 0, fmt.Errorf("apk: the RSA key has %d bits; use %d or more", bits, minRSABits)
		}
		return algRSA, nil
	case *ecdsa.PublicKey:
		if p.Curve != elliptic.P256() {
			return 0, fmt.Errorf("apk: the ECDSA key is on %s; use P-256 or an RSA key", p.Curve.Params().Name)
		}
		return algECDSA, nil
	}
	return 0, fmt.Errorf("apk: a %T cannot sign an APK; use an RSA or an ECDSA P-256 key", k.Signer.Public())
}

// contentDigest is the digest of the three parts of the file that the
// signature covers: the entries, the central directory and its end record.
func contentDigest(parts ...[]byte) []byte {
	var digests []byte
	n := 0
	for _, p := range parts {
		for len(p) > 0 {
			c := p[:min(len(p), chunkSize)]
			p = p[len(c):]
			h := sha256.New()
			h.Write(words([]byte{chunkPrefix}, uint32(len(c))))
			h.Write(c)
			digests = h.Sum(digests)
			n++
		}
	}
	h := sha256.New()
	h.Write(words([]byte{topPrefix}, uint32(n)))
	h.Write(digests)
	return h.Sum(nil)
}

// prefixed returns the parts joined, after their length.
func prefixed(parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	b := words(make([]byte, 0, 4+n), uint32(n))
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// signingBlock is the APK Signing Block with one v2 signer. end is the end
// record with the directory right after the entries, as it is digested.
func signingBlock(key *Key, alg uint32, entries, directory, end []byte) ([]byte, error) {
	digest := prefixed(words(nil, alg), prefixed(contentDigest(entries, directory, end)))
	signed := append(prefixed(digest), prefixed(prefixed(key.Cert.Raw))...)
	signed = append(signed, prefixed()...) // no additional attributes

	hash := sha256.Sum256(signed)
	sig, err := key.Signer.Sign(rand.Reader, hash[:], crypto.SHA256)
	if err != nil {
		return nil, fmt.Errorf("apk: signing: %w", err)
	}
	signer := prefixed(
		prefixed(signed),
		prefixed(prefixed(words(nil, alg), prefixed(sig))),
		prefixed(key.Cert.RawSubjectPublicKeyInfo),
	)
	v2 := prefixed(signer) // the sequence of signers

	pair := le.AppendUint64(nil, uint64(4+len(v2)))
	pair = words(pair, schemeV2)
	pair = append(pair, v2...)
	// The size does not count its first field: the pairs, the size again and
	// the magic.
	size := uint64(len(pair) + 8 + len(signingMagic))
	block := le.AppendUint64(nil, size)
	block = append(block, pair...)
	block = le.AppendUint64(block, size)
	return append(block, signingMagic...), nil
}
