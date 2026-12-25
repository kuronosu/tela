package apk

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/xml"
	"image"
	"image/color"
	"image/png"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// pngImage is a PNG of the given size, of one color.
func pngImage(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		copy(img.Pix[i:], []byte{200, 80, 40, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// library writes n bytes that do not compress to a file.
func library(t *testing.T, n int) string {
	t.Helper()
	data := make([]byte, n)
	x := uint32(n)
	for i := range data {
		x = x*1664525 + 1013904223
		data[i] = byte(x >> 24)
	}
	path := filepath.Join(t.TempDir(), "libapp.so")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func testApp(t *testing.T) App {
	t.Helper()
	return App{
		ID:         "dev.telaui.test",
		Name:       "Tela Test é 漢 😀",
		Version:    "1.2.3",
		Code:       7,
		Debuggable: true,
		Permissions: []string{
			"android.permission.POST_NOTIFICATIONS",
			"android.permission.CAMERA",
			"android.permission.INTERNET", // already there
			"android.permission.CAMERA",
		},
		Features: []string{"android.hardware.camera", "android.hardware.camera.autofocus", "android.hardware.camera"},
		Icon:     pngImage(t, 512, 512),
		Dex:      []byte("dex\n039\x00 not a real one"),
		// The sizes are past the chunks of the signature.
		Libs: map[string]string{"x86_64": library(t, 3<<20+5), "arm64-v8a": library(t, 1<<20)},
	}
}

var debugKey = sync.OnceValues(func() ([]byte, error) { return newDebugKey() })

// rsaKey is a debug key, made once for all the tests.
func rsaKey(t *testing.T) *Key {
	t.Helper()
	data, err := debugKey()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "debug.pem")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := DebugKey(path)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func selfSigned(t *testing.T, priv any, pub any) *x509.Certificate {
	t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test"},
		NotBefore:    time.Unix(0, 0),
		NotAfter:     time.Unix(1<<31, 0),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func ecdsaKey(t *testing.T) *Key {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &Key{Signer: priv, Cert: selfSigned(t, priv, &priv.PublicKey)}
}

func write(t *testing.T, app App, key *Key) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.apk")
	if err := Write(path, app, key); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPackage(t *testing.T) {
	app := testApp(t)
	names, entries := readZip(t, write(t, app, rsaKey(t)))

	want := []string{
		"AndroidManifest.xml", "resources.arsc", "res/mipmap/icon.png", "classes.dex",
		"lib/arm64-v8a/libapp.so", "lib/x86_64/libapp.so",
	}
	if !slices.Equal(names, want) {
		t.Errorf("entries %q, want %q", names, want)
	}
	for _, name := range names {
		e := entries[name]
		if name == "AndroidManifest.xml" {
			if e.method != 8 {
				t.Errorf("%s: method %d, want deflate", name, e.method)
			}
			continue
		}
		align := int64(4)
		if strings.HasSuffix(name, ".so") {
			align = 16384
		}
		if e.method != 0 || e.offset%align != 0 {
			t.Errorf("%s: method %d at %d, want stored at a multiple of %d", name, e.method, e.offset, align)
		}
	}
	if !bytes.Equal(entries["classes.dex"].data, app.Dex) {
		t.Error("classes.dex is not the dex")
	}
	for abi, path := range app.Libs {
		lib, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(entries["lib/"+abi+"/libapp.so"].data, lib) {
			t.Errorf("the library of %s differs", abi)
		}
	}

	var b strings.Builder
	decodeXML(t, entries["AndroidManifest.xml"].data).dump(&b, 0)
	golden(t, "manifest.txt", b.String())

	res := decodeTable(t, entries["resources.arsc"].data)
	wantRes := resource{id: 0x7f010000, pkg: app.ID, typ: "mipmap", key: "icon", density: 640, value: "res/mipmap/icon.png"}
	if len(res) != 1 || res[0] != wantRes {
		t.Errorf("resources %+v, want %+v", res, wantRes)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(entries[wantRes.value].data))
	if err != nil || cfg.Width != 192 || cfg.Height != 192 {
		t.Errorf("icon of %dx%d (%v), want 192x192", cfg.Width, cfg.Height, err)
	}
}

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("TELA_UPDATE") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs (TELA_UPDATE=1 rewrites it); got:\n%s", path, got)
	}
}

// The manifest is that of the Java shim, which the activity, the provider and
// the receiver are written for.
func TestShimManifest(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "..", "..", "internal", "platform", "android", "shim", "AndroidManifest.xml"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	// What aapt2 makes of the names in the XML.
	symbols := map[string]string{
		"true": "true", "false": "false",
		"singleTask":   "2",
		"adjustResize": "0x00000010",
		"orientation|screenSize|smallestScreenSize|screenLayout|density|uiMode|keyboard|keyboardHidden|navigation|fontScale|locale|layoutDirection": "0x40003ff4",
		"@android:style/Theme.DeviceDefault.DayNight": "@0x010302e3",
	}
	var want []string
	d := xml.NewDecoder(f)
	var stack []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			stack = append(stack, tok.Name.Local)
			path := strings.Join(stack, "/")
			want = append(want, path)
			for _, a := range tok.Attr {
				if a.Name.Space == "xmlns" {
					continue
				}
				v, ok := symbols[a.Value]
				switch {
				case ok:
				case a.Name.Local == "versionCode" || strings.HasSuffix(a.Name.Local, "SdkVersion"):
					v = a.Value
				default:
					v = `"` + a.Value + `"`
				}
				want = append(want, path+" "+a.Name.Local+"="+v)
			}
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		}
	}

	app := App{
		ID: "APP_ID", Name: "APP_NAME", Debuggable: true,
		Permissions: []string{"android.permission.POST_NOTIFICATIONS"},
	}
	var got []string
	var walk func(prefix string, e *xmlElement)
	walk = func(prefix string, e *xmlElement) {
		path := prefix + e.name
		got = append(got, path)
		for _, a := range e.attrs {
			_, v, _ := strings.Cut(a.String(), "=")
			got = append(got, path+" "+a.name+"="+v)
		}
		for _, c := range e.children {
			walk(path+"/", c)
		}
	}
	walk("", decodeXML(t, manifest(&app)))

	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("manifest:\n%s\nwant that of the shim:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestDefaults(t *testing.T) {
	app := testApp(t)
	app = App{ID: app.ID, Dex: app.Dex, Libs: app.Libs}
	_, entries := readZip(t, write(t, app, nil))
	if _, ok := entries["res/mipmap/icon.png"]; ok {
		t.Error("an icon without one in the App")
	}
	if res := decodeTable(t, entries["resources.arsc"].data); len(res) != 0 {
		t.Errorf("resources %+v, want none", res)
	}
	var b strings.Builder
	decodeXML(t, entries["AndroidManifest.xml"].data).dump(&b, 0)
	out := b.String()
	for _, want := range []string{`versionName(0x0101021c)="0.1"`, `versionCode(0x0101021b)=1`, `label(0x01010001)="dev.telaui.test"`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in:\n%s", want, out)
		}
	}
	for _, not := range []string{"debuggable", "icon(", "CAMERA", "uses-feature", "POST_NOTIFICATIONS"} {
		if strings.Contains(out, not) {
			t.Errorf("%s in:\n%s", not, out)
		}
	}
}

func TestSignature(t *testing.T) {
	app := testApp(t)
	for name, key := range map[string]*Key{"RSA": rsaKey(t), "ECDSA": ecdsaKey(t)} {
		t.Run(name, func(t *testing.T) {
			apk := write(t, app, key)
			cert, _, err := verifyV2(apk)
			if err != nil {
				t.Fatal(err)
			}
			if !cert.Equal(key.Cert) {
				t.Error("signed with another certificate")
			}
			// A change in any of the three sections breaks it.
			end := len(apk) - 22
			dir := u32(apk[end+16:])
			for what, at := range map[string]int{"first entry": 40, "library": len(apk) / 2, "directory": dir + 16, "end record": end + 10} {
				changed := bytes.Clone(apk)
				changed[at] ^= 1
				if _, _, err := verifyV2(changed); err == nil {
					t.Errorf("a changed %s verifies", what)
				}
			}
		})
	}
}

// The same App gives the same bytes, also the signature of an RSA key; a
// package without key is the signed one without its block.
func TestDeterminism(t *testing.T) {
	app := testApp(t)
	key := rsaKey(t)
	a := write(t, app, key)
	later := time.Now().Add(time.Hour)
	for _, path := range app.Libs {
		if err := os.Chtimes(path, later, later); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(a, write(t, app, key)) {
		t.Error("two signed packages of the same App differ")
	}

	plain := write(t, app, nil)
	if _, _, err := verifyV2(plain); err == nil {
		t.Error("a package without key is signed")
	}
	dir := u32(a[len(a)-6:])
	block := dir - 8 - u64(a[dir-24:])
	if !bytes.Equal(plain[:block], a[:block]) || !bytes.Equal(plain[block:len(plain)-22], a[dir:len(a)-22]) {
		t.Error("the unsigned package is not the signed one without its block")
	}
}

func TestReplace(t *testing.T) {
	app := testApp(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "app.apk")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := app
	bad.Libs = map[string]string{"arm64-v8a": filepath.Join(dir, "none.so")}
	err := Write(path, bad, nil)
	if err == nil || !strings.Contains(err.Error(), "the library for arm64-v8a") {
		t.Errorf("a missing library: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "old" {
		t.Error("a failed Write changed the file")
	}
	if err := Write(path, app, nil); err != nil {
		t.Fatal(err)
	}
	// Onto a folder, the rename fails: nothing is left behind.
	if err := os.Mkdir(filepath.Join(dir, "folder"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Write(filepath.Join(dir, "folder"), app, nil); err == nil {
		t.Error("wrote over a folder")
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 {
		t.Errorf("left in the folder: %v", left)
	}
}

func TestErrors(t *testing.T) {
	good := testApp(t)
	for _, tc := range []struct {
		name   string
		change func(*App)
		want   string
	}{
		{"empty ID", func(a *App) { a.ID = "" }, "two or more parts"},
		{"one segment", func(a *App) { a.ID = "notes" }, "two or more parts"},
		{"hyphen", func(a *App) { a.ID = "com.my-company.notes" }, "no hyphens"},
		{"digit first", func(a *App) { a.ID = "com.1password" }, "starting with a letter"},
		{"underscore first", func(a *App) { a.ID = "com._x" }, "starting with a letter"},
		{"empty segment", func(a *App) { a.ID = "com..x" }, "two or more parts"},
		{"long ID", func(a *App) { a.ID = "com." + strings.Repeat("a", 130) }, "127 at most"},
		{"negative code", func(a *App) { a.Code = -1 }, "out of range"},
		{"short permission", func(a *App) { a.Permissions = []string{"CAMERA"} }, `"android.permission.CAMERA"`},
		{"short feature", func(a *App) { a.Features = []string{"camera"} }, `"android.hardware.camera"`},
		{"no dex", func(a *App) { a.Dex = nil }, "no classes.dex"},
		{"no library", func(a *App) { a.Libs = nil }, "no library"},
		{"GOARCH as ABI", func(a *App) { a.Libs = map[string]string{"arm64": "x"} }, "arm64-v8a"},
		{"empty icon", func(a *App) { a.Icon = []byte{} }, "not a PNG"},
		{"JPEG icon", func(a *App) { a.Icon = []byte("\xff\xd8\xff") }, "not a PNG"},
		{"wide icon", func(a *App) { a.Icon = pngImage(t, 64, 32) }, "64x32; crop or pad"},
		{"huge icon", func(a *App) { a.Icon = pngImage(t, maxIconSide+1, maxIconSide+1) }, "scale it to"},
		{"cut icon", func(a *App) { a.Icon = a.Icon[:len(a.Icon)/2] }, "damaged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := good
			tc.change(&app)
			path := filepath.Join(t.TempDir(), "app.apk")
			err := Write(path, app, nil)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want one with %q", err, tc.want)
			}
			if _, err := os.Stat(path); err == nil {
				t.Error("wrote a package")
			}
		})
	}
}

func TestIcon(t *testing.T) {
	small := pngImage(t, 48, 48)
	got, err := launcherIcon(small)
	if err != nil || !bytes.Equal(got, small) {
		t.Errorf("a small icon is not kept as it is (%v)", err)
	}

	// Each pixel of the small one averages what it covers, and a
	// transparent pixel gives no color.
	img := image.NewNRGBA(image.Rect(0, 0, 3, 3))
	for y := range 3 {
		img.SetNRGBA(0, y, color.NRGBA{R: 255, A: 255})
		img.SetNRGBA(1, y, color.NRGBA{B: 255, A: 255})
		img.SetNRGBA(2, y, color.NRGBA{G: 255}) // transparent
	}
	dst := scaleDown(img, 2)
	// Each half is a pixel and a half of the source.
	for x, want := range []color.RGBA{{R: 170, B: 85, A: 255}, {B: 85, A: 85}} {
		for y := range 2 {
			if c := dst.RGBAAt(x, y); c != want {
				t.Errorf("pixel %d,%d is %v, want %v", x, y, c, want)
			}
		}
	}
}
