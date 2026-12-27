package ipa

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/binary"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

// verified is what an app's signature says, once checkApp has checked it.
type verified struct {
	id, team     string
	execFlags    uint64
	entitlements plist.Dict
	resources    plist.Dict
	certs        []*x509.Certificate
	signedAt     time.Time
}

// checkApp checks the whole signature of an app folder as a phone would,
// reading it with none of the code that wrote it.
func checkApp(t *testing.T, appDir string) verified {
	t.Helper()
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(appDir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	info, err := plist.UnmarshalDict(read("Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	executable := info["CFBundleExecutable"].(string)
	file := read(executable)

	// The load commands.
	l32 := func(at int) int { return int(binary.LittleEndian.Uint32(file[at:])) }
	l64 := func(at int) int { return int(binary.LittleEndian.Uint64(file[at:])) }
	var sigOff, sigSize, textSize, signatures int
	at := 32
	for range l32(16) {
		switch cmd := l32(at); cmd {
		case 0x1d:
			signatures++
			sigOff, sigSize = l32(at+8), l32(at+12)
		case 0x19:
			switch strings.TrimRight(string(file[at+8:at+24]), "\x00") {
			case "__TEXT":
				textSize = l64(at + 48)
			case "__LINKEDIT":
				vmsize, off, size := l64(at+32), l64(at+40), l64(at+48)
				if off+size != len(file) || vmsize < size || vmsize%16384 != 0 {
					t.Errorf("__LINKEDIT is %d+%d of %d bytes, %d in memory", off, size, len(file), vmsize)
				}
			}
		}
		at += l32(at + 4)
	}
	if at != 32+l32(20) || signatures != 1 {
		t.Fatalf("the load commands end at %d, not %d, with %d signatures", at, 32+l32(20), signatures)
	}
	if sigOff%16 != 0 || sigOff+sigSize != len(file) {
		t.Fatalf("the signature is %d+%d of %d bytes", sigOff, sigSize, len(file))
	}

	// The blobs.
	b32 := func(b []byte, at int) int { return int(binary.BigEndian.Uint32(b[at:])) }
	b64 := func(b []byte, at int) int { return int(binary.BigEndian.Uint64(b[at:])) }
	split := func(b []byte, magic int) map[int][]byte {
		t.Helper()
		if b32(b, 0) != magic {
			t.Fatalf("magic %#x, want %#x", b32(b, 0), magic)
		}
		b = b[:b32(b, 4)]
		blobs := map[int][]byte{}
		end := 12 + 8*b32(b, 8)
		for i := range b32(b, 8) {
			kind, off := b32(b, 12+8*i), b32(b, 16+8*i)
			if off != end {
				t.Fatalf("blob %#x is at %d, want %d", kind, off, end)
			}
			blobs[kind] = b[off : off+b32(b, off+4)]
			end = off + b32(b, off+4)
		}
		if end != len(b) {
			t.Fatalf("the blobs end at %d of %d", end, len(b))
		}
		return blobs
	}
	blobs := split(file[sigOff:], 0xfade0cc0)
	for _, b := range file[sigOff+b32(file, sigOff+4):] {
		if b != 0 {
			t.Fatal("there is something after the signature")
		}
	}

	// The code directory.
	cd := blobs[0]
	text := func(at int) string {
		s, _, _ := bytes.Cut(cd[at:], []byte{0})
		return string(s)
	}
	hashes, special, count, limit := b32(cd, 16), b32(cd, 24), b32(cd, 28), b32(cd, 32)
	if b32(cd, 0) != 0xfade0c02 || b32(cd, 8) != 0x20400 || b32(cd, 12) != 0 || cd[36] != 32 || cd[37] != 2 || cd[38] != 0 {
		t.Errorf("the code directory starts with %x", cd[:40])
	}
	if limit != sigOff {
		t.Errorf("%d bytes are signed, want %d", limit, sigOff)
	}
	if b64(cd, 64) != 0 || b64(cd, 72) != textSize {
		t.Errorf("the executable segment is %d+%d, want 0+%d", b64(cd, 64), b64(cd, 72), textSize)
	}
	if hashes+32*count != len(cd) {
		t.Errorf("the hashes end at %d of %d", hashes+32*count, len(cd))
	}
	hash := func(slot int) []byte { return cd[hashes+32*slot : hashes+32*slot+32] }
	page := 1 << cd[39]
	if want := (limit + page - 1) / page; count != want {
		t.Fatalf("%d pages, want %d", count, want)
	}
	for i := range count {
		if sum := sha256.Sum256(file[i*page : min((i+1)*page, limit)]); !bytes.Equal(sum[:], hash(i)) {
			t.Errorf("the hash of page %d is wrong", i)
		}
	}
	resources := read("_CodeSignature/CodeResources")
	parts := map[int][]byte{1: read("Info.plist"), 2: blobs[2], 3: resources, 5: blobs[5], 7: blobs[7]}
	if special != 7 || len(blobs) != 5 {
		t.Errorf("%d special slots and %d blobs", special, len(blobs))
	}
	for i := 1; i <= special; i++ {
		want := make([]byte, 32)
		if part, ok := parts[i]; ok {
			sum := sha256.Sum256(part)
			want = sum[:]
		}
		if !bytes.Equal(hash(-i), want) {
			t.Errorf("the hash of the special slot %d is wrong", i)
		}
	}
	v := verified{id: text(b32(cd, 20)), team: text(b32(cd, 48)), execFlags: uint64(b64(cd, 80))}

	// The entitlements, twice.
	if b32(blobs[5], 0) != 0xfade7171 || b32(blobs[7], 0) != 0xfade7172 {
		t.Error("the entitlements have a wrong magic")
	}
	if v.entitlements, err = plist.UnmarshalDict(blobs[5][8:]); err != nil {
		t.Fatal(err)
	}
	if again := readDER(t, blobs[7][8:]); !equalPlist(t, again, v.entitlements) {
		t.Errorf("the DER entitlements are %v, want %v", again, v.entitlements)
	}
	if r := split(blobs[2], 0xfade0c01); b32(r[3], 0) != 0xfade0c00 || !bytes.Contains(r[3], []byte(v.id)) {
		t.Errorf("the requirements are %x", blobs[2])
	}

	v.resources = checkResources(t, appDir, executable, resources)
	if b32(blobs[0x10000], 0) != 0xfade0b01 {
		t.Error("the CMS signature has a wrong magic")
	}
	v.certs, v.signedAt = checkCMS(t, blobs[0x10000][8:], cd)
	return v
}

func equalPlist(t *testing.T, a, b any) bool {
	t.Helper()
	x, err := plist.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := plist.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.Equal(x, y)
}

// readDER decodes DER entitlements.
func readDER(t *testing.T, der []byte) any {
	t.Helper()
	next := func(b []byte) (v asn1.RawValue, rest []byte) {
		rest, err := asn1.Unmarshal(b, &v)
		if err != nil {
			t.Fatal(err)
		}
		return v, rest
	}
	var value func(v asn1.RawValue) any
	value = func(v asn1.RawValue) any {
		switch b := v.Bytes; v.FullBytes[0] {
		case 1:
			return b[0] == 0xff
		case 2:
			var n int64
			if _, err := asn1.Unmarshal(v.FullBytes, &n); err != nil {
				t.Fatal(err)
			}
			return n
		case 12:
			return string(b)
		case 0x30:
			out := plist.Array{}
			for len(b) > 0 {
				var e asn1.RawValue
				e, b = next(b)
				out = append(out, value(e))
			}
			return out
		case 0xb0:
			out, last := plist.Dict{}, ""
			for len(b) > 0 {
				var pair asn1.RawValue
				pair, b = next(b)
				k, rest := next(pair.Bytes)
				e, rest := next(rest)
				if len(rest) != 0 || string(k.Bytes) <= last {
					t.Fatalf("the key %q is out of order or has more than a value", k.Bytes)
				}
				last = string(k.Bytes)
				out[last] = value(e)
			}
			return out
		}
		t.Fatalf("unknown DER tag %#x", v.FullBytes[0])
		return nil
	}
	top, rest := next(der)
	if top.FullBytes[0] != 0x70 || len(rest) != 0 || !bytes.HasPrefix(top.Bytes, []byte{2, 1, 1}) {
		t.Fatalf("the DER entitlements start with %x", der[:8])
	}
	d, _ := next(top.Bytes[3:])
	return value(d)
}

// checkResources checks CodeResources against the files of the app.
func checkResources(t *testing.T, appDir, executable string, data []byte) plist.Dict {
	t.Helper()
	d, err := plist.UnmarshalDict(data)
	if err != nil {
		t.Fatal(err)
	}
	files, files2 := d["files"].(plist.Dict), d["files2"].(plist.Dict)
	seen, seen2 := 0, 0
	err = filepath.WalkDir(appDir, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		name, _ := filepath.Rel(appDir, path)
		name = filepath.ToSlash(name)
		if name == executable || strings.HasPrefix(name, "_CodeSignature/") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		optional := strings.Contains(name, ".lproj/") && !strings.HasPrefix(name, "Base.lproj/")
		if !strings.HasSuffix(name, ".lproj/locversion.plist") {
			seen++
			sum := sha1.Sum(content)
			var want any = sum[:]
			if optional {
				want = plist.Dict{"hash": sum[:], "optional": true}
			}
			if files[name] == nil || !equalPlist(t, files[name], want) {
				t.Errorf("files has %v for %s, want %v", files[name], name, want)
			}
			if name != "Info.plist" && name != "PkgInfo" && filepath.Base(name) != ".DS_Store" {
				seen2++
				sum := sha256.Sum256(content)
				want := plist.Dict{"hash2": sum[:]}
				if optional {
					want["optional"] = true
				}
				if files2[name] == nil || !equalPlist(t, files2[name], want) {
					t.Errorf("files2 has %v for %s, want %v", files2[name], name, want)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != seen || len(files2) != seen2 {
		t.Errorf("CodeResources lists %d and %d files, want %d and %d", len(files), len(files2), seen, seen2)
	}
	return d
}

// checkCMS checks the CMS signature of the code directory, and returns its
// certificates and its time.
func checkCMS(t *testing.T, der, directory []byte) ([]*x509.Certificate, time.Time) {
	t.Helper()
	type algorithm struct {
		OID    asn1.ObjectIdentifier
		Params asn1.RawValue `asn1:"optional"`
	}
	type attribute struct {
		OID    asn1.ObjectIdentifier
		Values []asn1.RawValue `asn1:"set"`
	}
	var outer struct {
		OID    asn1.ObjectIdentifier
		Signed struct {
			Version int
			Digests []algorithm `asn1:"set"`
			Content struct{ OID asn1.ObjectIdentifier }
			Certs   asn1.RawValue `asn1:"tag:0"`
			Signers []struct {
				Version int
				Issuer  struct {
					Name   asn1.RawValue
					Serial asn1.RawValue
				}
				Digest     algorithm
				Attributes asn1.RawValue `asn1:"tag:0"`
				Algorithm  algorithm
				Signature  []byte
			} `asn1:"set"`
		} `asn1:"explicit,tag:0"`
	}
	if rest, err := asn1.Unmarshal(der, &outer); err != nil || len(rest) != 0 {
		t.Fatalf("the CMS signature: %v, %d bytes over", err, len(rest))
	}
	certs, err := x509.ParseCertificates(outer.Signed.Certs.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if len(outer.Signed.Signers) != 1 {
		t.Fatalf("%d signers", len(outer.Signed.Signers))
	}
	s := outer.Signed.Signers[0]
	var serial asn1.RawValue
	if b, err := asn1.Marshal(certs[0].SerialNumber); err != nil {
		t.Fatal(err)
	} else if _, err := asn1.Unmarshal(b, &serial); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(s.Issuer.Name.FullBytes, certs[0].RawIssuer) || !bytes.Equal(s.Issuer.Serial.FullBytes, serial.FullBytes) {
		t.Error("the signer is not the first certificate")
	}

	digest := sha256.Sum256(directory)
	var at time.Time
	attributes := map[string]asn1.RawValue{}
	var last []byte
	for rest := s.Attributes.Bytes; len(rest) > 0; {
		before := rest
		var a attribute
		if rest, err = asn1.Unmarshal(rest, &a); err != nil || len(a.Values) != 1 {
			t.Fatalf("an attribute: %v", err)
		}
		this := before[:len(before)-len(rest)]
		if bytes.Compare(last, this) >= 0 {
			t.Error("the attributes are not in DER order")
		}
		last = this
		attributes[a.OID.String()] = a.Values[0]
	}
	if len(attributes) != 5 {
		t.Errorf("%d attributes", len(attributes))
	}
	decode := func(oid string, v any) {
		t.Helper()
		if _, err := asn1.Unmarshal(attributes[oid].FullBytes, v); err != nil {
			t.Errorf("the attribute %s: %v", oid, err)
		}
	}
	var contentType asn1.ObjectIdentifier
	var sum, list []byte
	var agile struct {
		OID  asn1.ObjectIdentifier
		Hash []byte
	}
	decode("1.2.840.113549.1.9.3", &contentType)
	decode("1.2.840.113549.1.9.4", &sum)
	decode("1.2.840.113549.1.9.5", &at)
	decode("1.2.840.113635.100.9.1", &list)
	decode("1.2.840.113635.100.9.2", &agile)
	if contentType.String() != "1.2.840.113549.1.7.1" || !bytes.Equal(sum, digest[:]) {
		t.Error("the content type or the digest of the code directory is wrong")
	}
	if agile.OID.String() != "2.16.840.1.101.3.4.2.1" || !bytes.Equal(agile.Hash, digest[:]) {
		t.Errorf("the hash of the code directory is %v", agile)
	}
	hashes, err := plist.UnmarshalDict(list)
	if err != nil || !equalPlist(t, hashes, plist.Dict{"cdhashes": plist.Array{digest[:20]}}) {
		t.Errorf("the list of hashes is %v, %v", hashes, err)
	}

	signed := bytes.Clone(s.Attributes.FullBytes)
	signed[0] = 0x31
	sum256 := sha256.Sum256(signed)
	switch pub := certs[0].PublicKey.(type) {
	case *rsa.PublicKey:
		if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum256[:], s.Signature); err != nil {
			t.Error(err)
		}
	case *ecdsa.PublicKey:
		if !ecdsa.VerifyASN1(pub, sum256[:], s.Signature) {
			t.Error("the ECDSA signature is wrong")
		}
	}
	for i, c := range certs {
		if up := certs[min(i+1, len(certs)-1)]; c.CheckSignatureFrom(up) != nil {
			t.Errorf("%s is not signed by %s", c.Subject, up.Subject)
		}
	}
	return certs, at
}
