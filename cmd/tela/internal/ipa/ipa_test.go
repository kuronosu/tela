package ipa

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/plist"
)

var now = time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC)

// program is a small arm64 executable of iOS, as ld64.lld lays it out: a
// page of code, one of data and __LINKEDIT, at the end of which there may be
// a signature.
func program(signed bool, room int) []byte {
	const page = 16384
	linkedit := []byte(strings.Repeat("symbol", 101)) // not a multiple of 16
	var cmds []byte
	count := uint32(0)
	segment := func(name string, addr, vmsize, off, size uint64, sections ...uint32) {
		count++
		cmds = le.AppendUint32(cmds, 0x19)
		cmds = le.AppendUint32(cmds, uint32(72+80*len(sections)))
		cmds = append(cmds, (name + strings.Repeat("\x00", 16))[:16]...)
		for _, v := range []uint64{addr, vmsize, off, size} {
			cmds = le.AppendUint64(cmds, v)
		}
		for _, v := range []uint32{5, 5, uint32(len(sections)), 0} {
			cmds = le.AppendUint32(cmds, v)
		}
		for _, off := range sections {
			s := make([]byte, 80)
			copy(s, "__sect")
			le.PutUint32(s[48:], off)
			cmds = append(cmds, s...)
		}
	}
	size := 72*4 + 80*2 + 24 // the segments, their sections and the platform
	if signed {
		size += 16
	}
	const base = 1 << 32
	end := uint64(2*page + len(linkedit))
	signature := make([]byte, 0)
	if signed {
		signature = bytes.Repeat([]byte{0xad}, 500)
		linkedit = append(linkedit, make([]byte, align(len(linkedit), 16)-len(linkedit))...)
		end = uint64(2*page + len(linkedit))
	}
	segment("__PAGEZERO", 0, base, 0, 0)
	segment("__TEXT", base, page, 0, page, uint32(32+size+room))
	segment("__DATA", base+page, page, page, page, 0) // zeros, not in the file
	segment("__LINKEDIT", base+2*page, page, 2*page, uint64(len(linkedit)+len(signature)))
	count++
	for _, v := range []uint32{0x32, 24, 2, 15 << 16, 18 << 16, 0} { // LC_BUILD_VERSION
		cmds = le.AppendUint32(cmds, v)
	}
	if signed {
		count++
		for _, v := range []uint32{0x1d, 16, uint32(end), uint32(len(signature))} {
			cmds = le.AppendUint32(cmds, v)
		}
	}
	var out []byte
	for _, v := range []uint32{0xfeedfacf, 0x0100000c, 0, 2, count, uint32(len(cmds)), 0x200085, 0} {
		out = le.AppendUint32(out, v)
	}
	out = append(out, cmds...)
	out = append(out, make([]byte, room)...)
	for i := len(out); i < 2*page; i++ {
		out = append(out, byte(i*7))
	}
	return append(append(out, linkedit...), signature...)
}

// writeProgram writes data to a file and returns its path.
func writeProgram(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "program")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func testApp(t *testing.T, program []byte) App {
	return App{
		Name: "Tela Test é",
		Info: plist.Dict{
			"CFBundleIdentifier": "com.example.app",
			"CFBundleExecutable": "app",
			"UIDeviceFamily":     plist.Array{int64(1), int64(2)},
		},
		Program: writeProgram(t, program),
		Files: map[string][]byte{
			"icon.png":                     []byte("an icon"),
			"PkgInfo":                      []byte("APPL????"),
			"empty":                        nil,
			"en.lproj/a.strings":           []byte("hello"),
			"en.lproj/locversion.plist":    []byte("version"),
			"Base.lproj/a.strings":         []byte("base"),
			"data/deep/es.lproj/a.strings": []byte("hola"),
			"data/.DS_Store":               []byte("finder"),
		},
	}
}

func writeApp(t *testing.T, app App) string {
	t.Helper()
	dir, err := WriteApp(t.TempDir(), app)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// authority is a CA like Apple's: a root and an intermediate.
type authority struct {
	key                *ecdsa.PrivateKey
	intermediate, root *x509.Certificate
}

func issue(t testing.TB, name string, pub, signer any, parent *x509.Certificate, edit func(*x509.Certificate)) *x509.Certificate {
	t.Helper()
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: name, Organization: []string{"Test"}},
		NotBefore:    now.AddDate(-1, 0, 0),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	if edit != nil {
		edit(tmpl)
	}
	if parent == nil {
		parent = tmpl
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, pub, signer)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func ecKey(t testing.TB) *ecdsa.PrivateKey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func newAuthority(t testing.TB) authority {
	ca := func(c *x509.Certificate) {
		c.IsCA, c.BasicConstraintsValid, c.KeyUsage = true, true, x509.KeyUsageCertSign
	}
	rootKey, key := ecKey(t), ecKey(t)
	root := issue(t, "Test Root", rootKey.Public(), rootKey, nil, ca)
	return authority{key: key, root: root, intermediate: issue(t, "Test Intermediate", key.Public(), rootKey, root, ca)}
}

func (a authority) leaf(t testing.TB, name string, pub any, edit func(*x509.Certificate)) *x509.Certificate {
	t.Helper()
	return issue(t, name, pub, a.key, a.intermediate, edit)
}

func pemFile(t testing.TB, key any, certs ...*x509.Certificate) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	out := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	for _, c := range certs {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	return out
}

// profile is a .mobileprovision for the app ID, as Apple writes them but for
// the signature.
func profile(t testing.TB, appID string, edit func(plist.Dict), certs ...*x509.Certificate) []byte {
	t.Helper()
	list := plist.Array{}
	for _, c := range certs {
		list = append(list, c.Raw)
	}
	d := plist.Dict{
		"Name":                        "Test profile",
		"Platform":                    plist.Array{"iOS", "xrOS"},
		"TeamIdentifier":              plist.Array{"TEAMID1234"},
		"ApplicationIdentifierPrefix": plist.Array{"PREFIX1234"},
		"CreationDate":                now.AddDate(0, 0, -1),
		"ExpirationDate":              now.AddDate(0, 0, 6),
		"ProvisionedDevices":          plist.Array{"00008030-AAAA", "00008030-BBBB"},
		"DeveloperCertificates":       list,
		"Entitlements": plist.Dict{
			"application-identifier":                      "PREFIX1234." + appID,
			"com.apple.developer.team-identifier":         "TEAMID1234",
			"get-task-allow":                              true,
			"keychain-access-groups":                      plist.Array{"PREFIX1234.*", "com.apple.token"},
			"com.apple.developer.associated-domains":      "*",
			"com.apple.developer.ubiquity-kvstore":        "TEAMID1234.*",
			"com.example.number":                          int64(-300),
			"com.example.dict":                            plist.Dict{"b": false, "a": plist.Array{}},
			"com.apple.developer.pass-type-identifiers":   plist.Array{"*"},
			"com.apple.developer.nfc.readersession.kinds": strings.Repeat("long ", 60),
		},
	}
	if edit != nil {
		edit(d)
	}
	content, err := plist.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return tlv(tagSequence, oidSignedData, tlv(tagContext, tlv(tagSequence,
		derInt(1), tlv(tagSet, tlv(tagSequence, oidSHA256)),
		tlv(tagSequence, oidData, tlv(tagContext, tlv(tagOctets, content))),
		tlv(tagSet),
	)))
}

// rsaKey is an RSA key, as those of Apple's certificates, made once.
var rsaKey = sync.OnceValues(func() (*rsa.PrivateKey, error) { return rsa.GenerateKey(rand.Reader, 2048) })

func TestSign(t *testing.T) {
	ca := newAuthority(t)
	rsaKey, err := rsaKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name    string
		key     crypto.Signer
		appID   string
		program []byte
	}{
		{"rsa, as ld64.lld leaves the program", rsaKey, "com.example.app", program(true, 0)},
		{"ecdsa, program without a signature", ecKey(t), "com.example.*", program(false, 16)},
		{"any app", ecKey(t), "*", program(true, 100)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			leaf := ca.leaf(t, "Apple Development: Someone (ABCDE12345)", tt.key.Public(), nil)
			other := ca.leaf(t, "Another", ecKey(t).Public(), nil)
			id, err := NewIdentity(pemFile(t, tt.key, ca.root, ca.intermediate), profile(t, tt.appID, nil, other, leaf))
			if err != nil {
				t.Fatal(err)
			}
			if p := id.Profile; p.Name != "Test profile" || p.TeamID != "TEAMID1234" || p.AppID != tt.appID || len(p.Devices) != 2 || p.AllDevices {
				t.Errorf("the profile is %+v", p)
			}
			appDir := writeApp(t, testApp(t, tt.program))
			// Twice: an app that is signed can be signed again.
			for _, at := range []time.Time{now.Add(-time.Hour), now} {
				if err := Sign(appDir, id, at); err != nil {
					t.Fatal(err)
				}
				v := checkApp(t, appDir)
				if v.id != "com.example.app" || v.team != "TEAMID1234" || v.execFlags != 0x11 || !v.signedAt.Equal(at) {
					t.Errorf("signed as %q of %q at %v, with the flags %#x", v.id, v.team, v.signedAt, v.execFlags)
				}
				if !slices.EqualFunc(v.certs, []*x509.Certificate{leaf, ca.intermediate, ca.root}, (*x509.Certificate).Equal) {
					t.Errorf("the chain has %d certificates", len(v.certs))
				}
				want := plist.Dict{
					"application-identifier":                      "PREFIX1234.com.example.app",
					"com.apple.developer.team-identifier":         "TEAMID1234",
					"get-task-allow":                              true,
					"keychain-access-groups":                      plist.Array{"PREFIX1234.com.example.app", "com.apple.token"},
					"com.apple.developer.ubiquity-kvstore":        "TEAMID1234.com.example.app",
					"com.example.number":                          int64(-300),
					"com.example.dict":                            plist.Dict{"b": false, "a": plist.Array{}},
					"com.apple.developer.nfc.readersession.kinds": strings.Repeat("long ", 60),
				}
				if !equalPlist(t, v.entitlements, want) {
					t.Errorf("the entitlements are %v", v.entitlements)
				}
			}
			raw, err := os.ReadFile(filepath.Join(appDir, "embedded.mobileprovision"))
			if err != nil || !bytes.Equal(raw, id.Profile.Raw) {
				t.Errorf("the profile is not in the app: %v", err)
			}
		})
	}
}

// The bytes that codesign writes for these entitlements.
func TestDEREntitlements(t *testing.T) {
	got, err := derEntitlements(plist.Dict{"key3": int64(42), "key": false, "key2": true})
	want := "\x70\x25\x02\x01\x01\xb0\x20\x30\x08\x0c\x03key\x01\x01\x00\x30\x09\x0c\x04key2\x01\x01\xff\x30\x09\x0c\x04key3\x02\x01\x2a"
	if err != nil || string(got) != want {
		t.Errorf("%x, %v; want %x", got, err, want)
	}
	if _, err := derEntitlements(plist.Dict{"a": plist.Dict{"b": 1.5}}); err == nil || !strings.Contains(err.Error(), "a.b") {
		t.Errorf("a real number: %v", err)
	}
}

func TestAppleChain(t *testing.T) {
	wwdr, err := x509.ParseCertificate(appleWWDR)
	if err != nil {
		t.Fatal(err)
	}
	certs, err := chain(wwdr, nil)
	if err != nil || len(certs) != 2 || certs[1].Subject.CommonName != "Apple Root CA" {
		t.Errorf("%d certificates, %v", len(certs), err)
	}
	// The mark that the requirements ask of the issuer.
	if !slices.ContainsFunc(wwdr.Extensions, func(e pkix.Extension) bool { return e.Id.String() == "1.2.840.113635.100.6.2.1" }) {
		t.Error("the intermediate does not have Apple's mark")
	}
}

// fails checks that err says each of the words.
func fails(t *testing.T, err error, words ...string) {
	t.Helper()
	if err == nil {
		t.Errorf("no error; want one with %q", words)
		return
	}
	for _, w := range words {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("the error %q does not say %q", err, w)
		}
	}
}

func TestSignErrors(t *testing.T) {
	ca := newAuthority(t)
	key := ecKey(t)
	good := ca.leaf(t, "Apple Development: Someone", key.Public(), nil)
	chainPEM := pemFile(t, key, ca.intermediate, ca.root)
	expired := func(c *x509.Certificate) { c.NotAfter = now.AddDate(0, 0, -2) }
	for _, tt := range []struct {
		name    string
		profile []byte
		edit    func(*App)
		words   []string
	}{
		{"expired profile", profile(t, "com.example.app", func(d plist.Dict) { d["ExpirationDate"] = now.AddDate(0, 0, -1) }, good),
			nil, []string{"Test profile", "expired on 2026-12-24"}},
		{"another app", profile(t, "com.example.app.TEAMID1234", nil, good), nil, []string{"for the app ID com.example.app.TEAMID1234", "-id com.example.app.TEAMID1234"}},
		{"another wildcard", profile(t, "com.other.*", nil, good), nil, []string{"com.other.*", "-id com.other.app"}},
		{"expired certificate", profile(t, "*", nil, ca.leaf(t, "Old", key.Public(), expired)), nil, []string{`"Old" expired on 2026-12-23`}},
		{"nested code", profile(t, "*", nil, good), func(a *App) { a.Files["Frameworks/a.dylib"] = program(true, 0) },
			[]string{"Frameworks/a.dylib", "single executable"}},
		{"an entitlement without DER", profile(t, "*", func(d plist.Dict) { d["Entitlements"].(plist.Dict)["when"] = now }, good), nil, []string{"entitlements.when"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			id, err := NewIdentity(chainPEM, tt.profile)
			if err != nil {
				t.Fatal(err)
			}
			app := testApp(t, program(true, 0))
			if tt.edit != nil {
				tt.edit(&app)
			}
			fails(t, Sign(writeApp(t, app), id, now), tt.words...)
		})
	}

	// With room for no command, the linker has to have left one.
	id, err := NewIdentity(chainPEM, profile(t, "*", nil, good))
	if err != nil {
		t.Fatal(err)
	}
	fails(t, Sign(writeApp(t, testApp(t, program(false, 8))), id, now), "no room", "-adhoc_codesign")
}

func TestIdentityErrors(t *testing.T) {
	ca := newAuthority(t)
	key := ecKey(t)
	leaf := ca.leaf(t, "Someone", key.Public(), nil)
	good := profile(t, "*", nil, leaf)
	plain := pemFile(t, key, ca.intermediate, ca.root)
	for _, tt := range []struct {
		name         string
		key, profile []byte
		words        []string
	}{
		{"another key", pemFile(t, ecKey(t)), good, []string{"not that of any certificate", "Someone"}},
		{"unknown issuer", pemFile(t, key), good, []string{"Test Intermediate", "PEM"}},
		{"encrypted", []byte("-----BEGIN ENCRYPTED PRIVATE KEY-----\nAAAA\n-----END ENCRYPTED PRIVATE KEY-----\n"), good, []string{"is encrypted", "openssl"}},
		{"old encryption", []byte("-----BEGIN RSA PRIVATE KEY-----\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC,00\n\nAAAA\n-----END RSA PRIVATE KEY-----\n"), good, []string{"is encrypted"}},
		{"p12", []byte{0x30, 0x82, 1, 2}, good, []string{".p12", "openssl"}},
		{"no key", plain[bytes.Index(plain, []byte("-----BEGIN CERT")):], good, []string{"no private key"}},
		{"not a profile", plain, []byte("hello"), []string{"not a provisioning profile"}},
		{"a Mac's", plain, profile(t, "*", func(d plist.Dict) { d["Platform"] = plist.Array{"OSX"} }, leaf), []string{"for OSX", "iOS"}},
		{"no certificates", plain, profile(t, "*", nil), []string{"no certificates"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewIdentity(tt.key, tt.profile)
			fails(t, err, tt.words...)
		})
	}
}

func TestReadIdentity(t *testing.T) {
	ca := newAuthority(t)
	key := ecKey(t)
	// A certificate and its renewal: the one that lasts, unless the file of
	// the key has the other.
	old := ca.leaf(t, "Old", key.Public(), nil)
	renewed := ca.leaf(t, "Renewed", key.Public(), func(c *x509.Certificate) { c.NotAfter = now.AddDate(2, 0, 0) })
	sec1, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	profilePath := filepath.Join(dir, "a.mobileprovision")
	if err := os.WriteFile(profilePath, profile(t, "*", nil, renewed, old), 0o600); err != nil {
		t.Fatal(err)
	}
	above := pemFile(t, key, ca.intermediate, ca.root)
	above = above[bytes.Index(above, []byte("-----BEGIN CERT")):]
	for name, data := range map[string][]byte{
		"Renewed": append(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: sec1}), above...),
		"Old":     pemFile(t, key, ca.root, old, ca.intermediate),
	} {
		path := filepath.Join(dir, name+".pem")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		id, err := ReadIdentity(path, profilePath)
		if err != nil {
			t.Fatal(err)
		}
		if id.Cert.Subject.CommonName != name {
			t.Errorf("signs with %q, want %q", id.Cert.Subject.CommonName, name)
		}
	}
}

func TestCovers(t *testing.T) {
	for _, tt := range []struct {
		appID, bundle string
		want          bool
	}{
		{"com.example.app", "com.example.app", true},
		{"com.example.app", "com.example.app2", false},
		{"com.example.*", "com.example.app", true},
		{"com.example.*", "com.example.", false},
		{"com.example.*", "com.examples.app", false},
		{"*", "com.example.app", true},
	} {
		if got := (&Profile{AppID: tt.appID}).Covers(tt.bundle); got != tt.want {
			t.Errorf("%s covers %s: %v", tt.appID, tt.bundle, got)
		}
	}
}

func TestZip(t *testing.T) {
	app := testApp(t, program(true, 0))
	one, two := filepath.Join(t.TempDir(), "a.ipa"), filepath.Join(t.TempDir(), "b.ipa")
	for _, path := range []string{one, two} {
		if err := Zip(path, writeApp(t, app)); err != nil {
			t.Fatal(err)
		}
	}
	a, err := os.ReadFile(one)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(two); err != nil || !bytes.Equal(a, b) {
		t.Errorf("the same app is not the same .ipa (%v)", err)
	}
	z, err := zip.NewReader(bytes.NewReader(a), int64(len(a)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		want := os.FileMode(0o644)
		if f.Name == "Payload/Tela Test é.app/app" {
			want = 0o755
		} else if strings.HasSuffix(f.Name, "/") {
			want = os.ModeDir | 0o755
		}
		if f.Mode() != want {
			t.Errorf("%s has the mode %v, want %v", f.Name, f.Mode(), want)
		}
	}
	if !slices.IsSorted(names) || len(names) != 1+6+10 {
		t.Errorf("the entries are %q", names)
	}
	if left, err := filepath.Glob(filepath.Join(filepath.Dir(one), ".ipa-*")); err != nil || len(left) != 0 {
		t.Errorf("temporary files stay: %v, %v", left, err)
	}
}

func TestWriteApp(t *testing.T) {
	dir := t.TempDir()
	app := testApp(t, program(true, 0))
	for range 2 { // the second replaces the first
		path, err := WriteApp(dir, app)
		if err != nil {
			t.Fatal(err)
		}
		if path != filepath.Join(dir, "Tela Test é.app") {
			t.Errorf("written to %s", path)
		}
		_, err = os.Stat(filepath.Join(path, "icon.png"))
		if gone := app.Files["icon.png"] == nil; gone != os.IsNotExist(err) {
			t.Errorf("icon.png: %v", err)
		}
		delete(app.Files, "icon.png")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("%d entries in the folder, %v", len(entries), err)
	}

	fat := append([]byte{0xca, 0xfe, 0xba, 0xbe, 0, 0, 0, 2}, make([]byte, 64)...)
	x86 := program(true, 0)
	x86[4] = 7
	for _, tt := range []struct {
		name  string
		edit  func(*App)
		words []string
	}{
		{"name", func(a *App) { a.Name = "../x" }, []string{`"../x"`}},
		{"no name", func(a *App) { a.Name = "" }, []string{"no name"}},
		{"bundle ID", func(a *App) { a.Info["CFBundleIdentifier"] = "com.example.my_app" }, []string{"com.example.my_app", "hyphens"}},
		{"executable", func(a *App) { a.Info["CFBundleExecutable"] = "a/b" }, []string{"a/b"}},
		{"file outside", func(a *App) { a.Files["../a"] = nil }, []string{`"../a"`}},
		{"file taken", func(a *App) { a.Files["_CodeSignature/a"] = nil }, []string{"_CodeSignature/a"}},
		{"fat", func(a *App) { a.Program = writeProgram(t, fat) }, []string{"universal", "lipo"}},
		{"x86", func(a *App) { a.Program = writeProgram(t, x86) }, []string{"another processor", "arm64"}},
		{"ELF", func(a *App) { a.Program = writeProgram(t, []byte("\x7fELF"+strings.Repeat("\x00", 64))) }, []string{"not a Mach-O"}},
		{"cut", func(a *App) { a.Program = writeProgram(t, program(true, 0)[:33000]) }, []string{"damaged"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := testApp(t, program(true, 0))
			tt.edit(&app)
			_, err := WriteApp(t.TempDir(), app)
			fails(t, err, tt.words...)
		})
	}

	// A folder that is not an app is not deleted.
	other := filepath.Join(dir, "Other.app")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	app.Name = "Other"
	_, err := WriteApp(dir, app)
	fails(t, err, "is not an app")
}

// A damaged executable is an error, never a panic.
func TestDamagedMachO(t *testing.T) {
	for _, good := range [][]byte{program(true, 0), program(false, 16)} {
		for i := range 700 {
			for _, v := range []byte{0, 1, 0x7f, 0xff} {
				data := bytes.Clone(good)
				data[i] = v
				if m, err := parseMachO(data); err == nil {
					_, _ = m.prepare(4096)
				}
			}
		}
	}
}
