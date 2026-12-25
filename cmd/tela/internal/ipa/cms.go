package ipa

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/asn1"
	"errors"
	"fmt"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

// The object identifiers of a signature (RFC 5652, RFC 5754), and Apple's
// two for the hashes of the code directories.
var (
	oidData          = oid(1, 2, 840, 113549, 1, 7, 1)
	oidSignedData    = oid(1, 2, 840, 113549, 1, 7, 2)
	oidContentType   = oid(1, 2, 840, 113549, 1, 9, 3)
	oidMessageDigest = oid(1, 2, 840, 113549, 1, 9, 4)
	oidSigningTime   = oid(1, 2, 840, 113549, 1, 9, 5)
	oidSHA256        = oid(2, 16, 840, 1, 101, 3, 4, 2, 1)
	oidRSA           = oid(1, 2, 840, 113549, 1, 1, 1)
	oidECDSA         = oid(1, 2, 840, 10045, 4, 3, 2) // with SHA-256
	oidCDHashesPlist = oid(1, 2, 840, 113635, 100, 9, 1)
	oidCDHashes      = oid(1, 2, 840, 113635, 100, 9, 2)
)

func oid(n ...int) []byte {
	b, err := asn1.Marshal(asn1.ObjectIdentifier(n))
	if err != nil {
		panic(err)
	}
	return b
}

// cdHashSize is the length of the hash that names a code directory.
const cdHashSize = 20

// cmsSignature is the detached CMS SignedData over a code directory, with the
// attributes that codesign signs.
func cmsSignature(id *Identity, directory []byte, now time.Time) ([]byte, error) {
	digest := sha256.Sum256(directory)
	hashes, err := plist.Marshal(plist.Dict{"cdhashes": plist.Array{digest[:cdHashSize]}})
	if err != nil {
		return nil, err
	}
	when, err := asn1.Marshal(now.UTC().Truncate(time.Second))
	if err != nil {
		return nil, fmt.Errorf("ipa: the signing time: %w", err)
	}
	attribute := func(oid, value []byte) []byte {
		return tlv(tagSequence, oid, tlv(tagSet, value))
	}
	attributes := [][]byte{
		attribute(oidContentType, oidData),
		attribute(oidSigningTime, when),
		attribute(oidMessageDigest, tlv(tagOctets, digest[:])),
		attribute(oidCDHashesPlist, tlv(tagOctets, hashes)),
		attribute(oidCDHashes, tlv(tagSequence, oidSHA256, tlv(tagOctets, digest[:]))),
	}
	// What is signed is the SET, not the [0] that takes its place below.
	hash := sha256.Sum256(setOf(tagSet, attributes...))
	signature, err := id.signer.Sign(rand.Reader, hash[:], crypto.SHA256)
	if err != nil {
		return nil, fmt.Errorf("ipa: signing: %w", err)
	}

	null := tlv(tagNull)
	var algorithm []byte
	switch id.signer.Public().(type) {
	case *rsa.PublicKey:
		algorithm = tlv(tagSequence, oidRSA, null)
	case *ecdsa.PublicKey:
		algorithm = tlv(tagSequence, oidECDSA)
	default:
		return nil, errors.New("ipa: the key is neither RSA nor ECDSA")
	}
	sha := tlv(tagSequence, oidSHA256, null)
	serial, err := asn1.Marshal(id.Cert.SerialNumber)
	if err != nil {
		return nil, fmt.Errorf("ipa: the serial number of the certificate: %w", err)
	}
	signer := tlv(tagSequence,
		derInt(1),
		tlv(tagSequence, id.Cert.RawIssuer, serial),
		sha,
		setOf(tagContext, attributes...),
		algorithm,
		tlv(tagOctets, signature),
	)
	var certs [][]byte
	for _, c := range id.chain {
		certs = append(certs, c.Raw)
	}
	return tlv(tagSequence, oidSignedData, tlv(tagContext, tlv(tagSequence,
		derInt(1),
		tlv(tagSet, sha),
		tlv(tagSequence, oidData), // detached: no content
		tlv(tagContext, certs...),
		tlv(tagSet, signer),
	))), nil
}

// cmsContent returns what a CMS SignedData holds. It does not check who
// signed it: the phone does.
func cmsContent(data []byte) ([]byte, error) {
	var m struct {
		Type   asn1.ObjectIdentifier
		Signed struct { // and the certificates and signers after these
			Version int
			Digests asn1.RawValue
			Content struct {
				Type asn1.ObjectIdentifier
				Data []byte `asn1:"explicit,optional,tag:0"`
			}
		} `asn1:"explicit,tag:0"`
	}
	if _, err := asn1.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if len(m.Signed.Content.Data) == 0 {
		return nil, errors.New("there is nothing in it")
	}
	return m.Signed.Content.Data, nil
}
