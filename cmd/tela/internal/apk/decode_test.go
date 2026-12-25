package apk

// Readers of the package for the tests, written from the formats and not from
// the writers: they share no constant or helper with them.

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"unicode/utf16"
)

func u16(b []byte) int { return int(binary.LittleEndian.Uint16(b)) }
func u32(b []byte) int { return int(binary.LittleEndian.Uint32(b)) }
func u64(b []byte) int { return int(binary.LittleEndian.Uint64(b)) }

type rawChunk struct {
	typ, header int
	all         []byte
}

func (c rawChunk) body() []byte { return c.all[c.header:] }

// chunks cuts b in chunks, each a multiple of 4 bytes long.
func chunks(t *testing.T, b []byte) []rawChunk {
	t.Helper()
	var out []rawChunk
	for len(b) > 0 {
		if len(b) < 8 || u32(b[4:]) > len(b) || u32(b[4:]) < u16(b[2:]) || u32(b[4:])%4 != 0 || u16(b[2:]) < 8 {
			t.Fatalf("bad chunk: % x", b[:min(len(b), 16)])
		}
		size := u32(b[4:])
		out = append(out, rawChunk{typ: u16(b), header: u16(b[2:]), all: b[:size]})
		b = b[size:]
	}
	return out
}

func stringPool(t *testing.T, c rawChunk) []string {
	t.Helper()
	if c.typ != 1 || c.header != 28 || u32(c.all[16:]) != 0 {
		t.Fatalf("not a UTF-16 string pool: type %#x, header %d", c.typ, c.header)
	}
	n, start := u32(c.all[8:]), u32(c.all[20:])
	out := make([]string, n)
	for i := range out {
		p := start + u32(c.all[c.header+4*i:])
		length := u16(c.all[p:])
		p += 2
		if length&0x8000 != 0 {
			length = (length&0x7fff)<<16 | u16(c.all[p:])
			p += 2
		}
		u := make([]uint16, length)
		for j := range u {
			u[j] = binary.LittleEndian.Uint16(c.all[p+2*j:])
		}
		if u16(c.all[p+2*length:]) != 0 {
			t.Fatalf("string %d has no zero after it", i)
		}
		out[i] = string(utf16.Decode(u))
	}
	return out
}

type xmlElement struct {
	name     string
	attrs    []xmlAttr
	children []*xmlElement
}

type xmlAttr struct {
	ns, name string
	id       int
	typ      int
	data     uint32
	text     string
}

func (a xmlAttr) String() string {
	name := a.name
	if a.ns != "" {
		name = fmt.Sprintf("%s:%s(0x%08x)", a.ns, a.name, a.id)
	}
	switch a.typ {
	case 0x01:
		return fmt.Sprintf("%s=@0x%08x", name, a.data)
	case 0x03:
		return fmt.Sprintf("%s=%q", name, a.text)
	case 0x10:
		return fmt.Sprintf("%s=%d", name, int32(a.data))
	case 0x11:
		return fmt.Sprintf("%s=0x%08x", name, a.data)
	case 0x12:
		return fmt.Sprintf("%s=%v", name, a.data != 0)
	}
	return fmt.Sprintf("%s=?type %#x", name, a.typ)
}

func (e *xmlElement) dump(b *strings.Builder, depth int) {
	indent := strings.Repeat("  ", depth)
	fmt.Fprintf(b, "%sE: %s\n", indent, e.name)
	for _, a := range e.attrs {
		fmt.Fprintf(b, "%s  A: %s\n", indent, a)
	}
	for _, c := range e.children {
		c.dump(b, depth+1)
	}
}

// decodeXML reads a binary XML document and checks what the framework relies
// on: the resource map, and the order of the attributes.
func decodeXML(t *testing.T, doc []byte) *xmlElement {
	t.Helper()
	top := chunks(t, doc)
	if len(top) != 1 || top[0].typ != 3 {
		t.Fatal("not a binary XML document")
	}
	parts := chunks(t, top[0].body())
	strs := stringPool(t, parts[0])
	if parts[1].typ != 0x180 {
		t.Fatal("no resource map")
	}
	var ids []int
	for b := parts[1].body(); len(b) > 0; b = b[4:] {
		ids = append(ids, u32(b))
	}
	get := func(i int) string {
		if i == 0xffffffff {
			return ""
		}
		return strs[i]
	}

	var root *xmlElement
	var stack []*xmlElement
	namespaces := map[string]string{}
	for _, c := range parts[2:] {
		if c.header != 16 {
			t.Fatalf("node of type %#x with a header of %d", c.typ, c.header)
		}
		b := c.body()
		switch c.typ {
		case 0x100:
			namespaces[get(u32(b[4:]))] = get(u32(b))
		case 0x101:
			delete(namespaces, get(u32(b[4:])))
		case 0x102:
			e := &xmlElement{name: get(u32(b[4:]))}
			start, size, count := u16(b[8:]), u16(b[10:]), u16(b[12:])
			if start != 20 || size != 20 || len(b) != start+size*count {
				t.Fatalf("element %s: attributes at %d of %d bytes, %d of them in %d bytes", e.name, start, size, count, len(b))
			}
			last := 0
			for i := range count {
				p := b[start+size*i:]
				name := u32(p[4:])
				a := xmlAttr{name: get(name), typ: int(p[15]), data: uint32(u32(p[16:]))}
				if u16(p[12:]) != 8 || p[14] != 0 {
					t.Fatalf("%s %s: bad value", e.name, a.name)
				}
				if a.typ == 3 {
					a.text = get(int(a.data))
					if u32(p[8:]) != int(a.data) {
						t.Fatalf("%s %s: the raw value is another string", e.name, a.name)
					}
				} else if u32(p[8:]) != 0xffffffff {
					t.Fatalf("%s %s: a raw value on a typed one", e.name, a.name)
				}
				if ns := get(u32(p)); ns != "" {
					a.ns = namespaces[ns]
					if a.ns == "" || name >= len(ids) {
						t.Fatalf("%s %s: namespace %q or string %d without id", e.name, a.name, ns, name)
					}
					a.id = ids[name]
					if a.id <= last {
						t.Fatalf("%s: attribute %s out of the order of the ids", e.name, a.name)
					}
					last = a.id
				} else {
					last = 1 << 40
				}
				e.attrs = append(e.attrs, a)
			}
			if len(stack) == 0 {
				root = e
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, e)
			}
			stack = append(stack, e)
		case 0x103:
			if len(stack) == 0 || stack[len(stack)-1].name != get(u32(b[4:])) {
				t.Fatal("an end without its start")
			}
			stack = stack[:len(stack)-1]
		default:
			t.Fatalf("unknown node %#x", c.typ)
		}
	}
	if len(stack) != 0 || len(namespaces) != 0 || root == nil {
		t.Fatal("the document does not close")
	}
	return root
}

// resource is one entry of a resource table.
type resource struct {
	id            int
	pkg, typ, key string
	density       int
	value         string
}

// decodeTable reads a resources.arsc with at most one package, type and entry.
func decodeTable(t *testing.T, b []byte) []resource {
	t.Helper()
	top := chunks(t, b)
	if len(top) != 1 || top[0].typ != 2 || top[0].header != 12 {
		t.Fatal("not a resource table")
	}
	parts := chunks(t, top[0].body())
	values := stringPool(t, parts[0])
	if n := u32(top[0].all[8:]); n != len(parts)-1 {
		t.Fatalf("%d packages announced, %d there", n, len(parts)-1)
	}
	var out []resource
	for _, p := range parts[1:] {
		if p.typ != 0x200 || p.header != 288 {
			t.Fatalf("package of type %#x, header %d", p.typ, p.header)
		}
		var name []uint16
		for i := 12; u16(p.all[i:]) != 0; i += 2 {
			name = append(name, binary.LittleEndian.Uint16(p.all[i:]))
		}
		typeStrings, keyStrings := u32(p.all[268:]), u32(p.all[276:])
		inner := chunks(t, p.body())
		if len(inner) != 4 || typeStrings != p.header || keyStrings != p.header+len(inner[0].all) {
			t.Fatalf("package of %d chunks, strings at %d and %d", len(inner), typeStrings, keyStrings)
		}
		types, keys := stringPool(t, inner[0]), stringPool(t, inner[1])
		spec, typ := inner[2], inner[3]
		if spec.typ != 0x202 || spec.header != 16 || u32(spec.all[12:]) != 1 || len(spec.body()) != 4 || spec.all[8] != 1 {
			t.Fatal("bad type spec")
		}
		if typ.typ != 0x201 || typ.all[8] != 1 || u32(typ.all[12:]) != 1 || u32(typ.all[20:]) != typ.header-20 {
			t.Fatal("bad type")
		}
		entriesStart := u32(typ.all[16:])
		if entriesStart != typ.header+4 {
			t.Fatalf("entries at %d, header of %d", entriesStart, typ.header)
		}
		entry := typ.all[entriesStart+u32(typ.body()):]
		if u16(entry) != 8 || u16(entry[2:]) != 0 || u16(entry[8:]) != 8 || entry[11] != 3 {
			t.Fatal("bad entry")
		}
		out = append(out, resource{
			id:      u32(p.all[8:])<<24 | int(typ.all[8])<<16,
			pkg:     string(utf16.Decode(name)),
			typ:     types[typ.all[8]-1],
			key:     keys[u32(entry[4:])],
			density: u16(typ.all[20+14:]),
			value:   values[u32(entry[12:])],
		})
	}
	return out
}

type apkEntry struct {
	data   []byte
	method uint16
	offset int64 // of the data in the file
}

// readZip reads the entries, and checks that each local header says all of
// its entry: no data descriptors, and the same sizes as the directory.
func readZip(t *testing.T, apk []byte) (names []string, entries map[string]apkEntry) {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(apk), int64(len(apk)))
	if err != nil {
		t.Fatal(err)
	}
	entries = map[string]apkEntry{}
	end := int64(0) // of the entry before
	for _, f := range r.File {
		offset, err := f.DataOffset()
		if err != nil {
			t.Fatal(err)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc) // checks the CRC
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		h := apk[end:]
		if u32(h) != 0x04034b50 || u16(h[6:]) != 0 || f.Flags != 0 {
			t.Fatalf("%s: no local header after the entry before, or flags", f.Name)
		}
		if u16(h[8:]) != int(f.Method) || uint32(u32(h[14:])) != f.CRC32 || u32(h[18:]) != int(f.CompressedSize64) || u32(h[22:]) != int(f.UncompressedSize64) {
			t.Fatalf("%s: the local header differs from the directory", f.Name)
		}
		if f.ModifiedDate != 0x21 || f.ModifiedTime != 0 {
			t.Fatalf("%s: date %#x %#x, not the fixed one", f.Name, f.ModifiedDate, f.ModifiedTime)
		}
		if int64(30+u16(h[26:])+u16(h[28:]))+end != offset {
			t.Fatalf("%s: the data does not follow the header", f.Name)
		}
		end = offset + int64(f.CompressedSize64)
		names = append(names, f.Name)
		entries[f.Name] = apkEntry{data: data, method: f.Method, offset: offset}
	}
	return names, entries
}

// reader takes length-prefixed values.
type reader struct {
	b   []byte
	bad bool
}

func (r *reader) take(n int) []byte {
	if n < 0 || n > len(r.b) {
		r.bad, r.b = true, nil
		return nil
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) word() int {
	if v := r.take(4); v != nil {
		return u32(v)
	}
	return 0
}

func (r *reader) prefixed() *reader {
	n := r.word()
	return &reader{b: r.take(n), bad: r.bad}
}

// verifyV2 verifies the APK Signature Scheme v2 of a package with one signer
// and returns its certificate and the signature's algorithm.
func verifyV2(apk []byte) (*x509.Certificate, int, error) {
	end := len(apk) - 22
	if end < 0 || u32(apk[end:]) != 0x06054b50 {
		return nil, 0, errors.New("no end of central directory at the end")
	}
	size, dir := u32(apk[end+12:]), u32(apk[end+16:])
	if dir+size != end || dir < 32 || string(apk[dir-16:dir]) != "APK Sig Block 42" {
		return nil, 0, errors.New("no signing block before the central directory")
	}
	block := dir - 8 - u64(apk[dir-24:])
	if block < 0 || u64(apk[block:]) != u64(apk[dir-24:]) {
		return nil, 0, errors.New("the two sizes of the signing block differ")
	}
	var v2 []byte
	for p := apk[block+8 : dir-24]; len(p) > 0; {
		n := u64(p)
		if n < 4 || n > len(p)-8 {
			return nil, 0, errors.New("bad pair in the signing block")
		}
		if u32(p[8:]) == 0x7109871a {
			v2 = p[12 : 8+n]
		}
		p = p[8+n:]
	}
	if v2 == nil {
		return nil, 0, errors.New("no v2 block")
	}

	outer := &reader{b: v2}
	signers := outer.prefixed()
	signer := signers.prefixed()
	signed := signer.prefixed()
	signedBytes := signed.b
	signatures := signer.prefixed()
	public := signer.prefixed().b
	if outer.bad || signer.bad || signatures.bad || len(outer.b)+len(signers.b)+len(signer.b) != 0 {
		return nil, 0, errors.New("bad v2 block")
	}

	digests := signed.prefixed()
	digest := digests.prefixed()
	digestAlg, want := digest.word(), digest.prefixed().b
	certs := signed.prefixed()
	der := certs.prefixed().b
	attrs := signed.prefixed()
	if signed.bad || digest.bad || len(digests.b)+len(certs.b)+len(attrs.b)+len(signed.b) != 0 {
		return nil, 0, errors.New("bad signed data")
	}
	signature := signatures.prefixed()
	alg, sig := signature.word(), signature.prefixed().b
	if signature.bad || len(signatures.b) != 0 || alg != digestAlg {
		return nil, 0, errors.New("bad signatures, or another algorithm than the digest's")
	}

	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, 0, err
	}
	if !bytes.Equal(public, cert.RawSubjectPublicKeyInfo) {
		return nil, 0, errors.New("the public key is not the certificate's")
	}
	hash := sha256.Sum256(signedBytes)
	switch key := cert.PublicKey.(type) {
	case *rsa.PublicKey:
		if alg != 0x0103 {
			return nil, 0, fmt.Errorf("algorithm %#x for an RSA key", alg)
		}
		err = rsa.VerifyPKCS1v15(key, crypto.SHA256, hash[:], sig)
	case *ecdsa.PublicKey:
		if alg != 0x0201 {
			return nil, 0, fmt.Errorf("algorithm %#x for an ECDSA key", alg)
		}
		if !ecdsa.VerifyASN1(key, hash[:], sig) {
			err = errors.New("the ECDSA signature does not verify")
		}
	default:
		err = fmt.Errorf("a key of type %T", key)
	}
	if err != nil {
		return nil, 0, err
	}

	// The three sections, the end record saying that the directory is where
	// the block is.
	record := bytes.Clone(apk[end:])
	binary.LittleEndian.PutUint32(record[16:], uint32(block))
	var chunkDigests []byte
	count := 0
	for _, section := range [][]byte{apk[:block], apk[dir:end], record} {
		for start := 0; start < len(section); start += 1048576 {
			c := section[start:min(start+1048576, len(section))]
			msg := binary.LittleEndian.AppendUint32([]byte{0xa5}, uint32(len(c)))
			d := sha256.Sum256(append(msg, c...))
			chunkDigests = append(chunkDigests, d[:]...)
			count++
		}
	}
	msg := binary.LittleEndian.AppendUint32([]byte{0x5a}, uint32(count))
	got := sha256.Sum256(append(msg, chunkDigests...))
	if !bytes.Equal(got[:], want) {
		return nil, 0, errors.New("the digest of the contents differs")
	}
	return cert, alg, nil
}
