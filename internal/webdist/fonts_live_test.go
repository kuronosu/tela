package webdist

import (
	"bytes"
	"image/color"
	"image/png"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/assets/fonts/sourceserif4"
	"github.com/kuronosu/tela/internal/testutil/chromium"
)

// TestLiveFonts runs an app that embeds no font: its page fetches the ones
// its text needs, when it needs them, and shows no missing glyphs before.
func TestLiveFonts(t *testing.T) {
	fonts := Fonts()
	site := Site{Title: "Fonts", NoFiles: true, FirstFont: fonts[0].First(),
		Fonts: append(fonts, Font{Name: "mine.ttf", Data: sourceserif4.Upright})}
	files := Files(liveSite(t, "fonts", site))
	short := map[string]string{"mine.ttf": "mine"}
	for _, f := range fonts {
		short[f.Name], short[f.LatinName] = f.Family, f.Family+" latin"
	}
	var mu sync.Mutex
	var asked []string
	hold := make(chan struct{})
	url := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".ttf") {
			name := short[path.Base(r.URL.Path)]
			mu.Lock()
			asked = append(asked, name)
			mu.Unlock()
			if name != "Inter latin" {
				<-hold
			}
		}
		files.ServeHTTP(w, r)
	}))
	want := func(names ...string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			got := slices.Clone(asked)
			mu.Unlock()
			if slices.Equal(got, names) {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("the page asked for %q, want %q", got, names)
			}
		}
	}
	p := filesPage{chromium.Launch(t, chromium.Options{}), t}
	p.open(url)
	want("Inter latin")
	// ink is the number of dark or colored pixels of row i.
	ink := func(i int) (n, colored int) {
		t.Helper()
		m, err := png.Decode(bytes.NewReader(p.Screenshot()))
		if err != nil {
			t.Fatal(err)
		}
		for y := 40 * i; y < 40*(i+1); y++ {
			for x := range min(300, m.Bounds().Dx()) {
				c := color.RGBAModel.Convert(m.At(x, y)).(color.RGBA)
				if hi, lo := max(c.R, c.G, c.B), min(c.R, c.G, c.B); hi < 128 || hi-lo > 60 {
					n++
					if hi-lo > 60 {
						colored++
					}
				}
			}
		}
		return n, colored
	}
	drawn := func(i int, color bool) {
		t.Helper()
		var n, c int
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if n, c = ink(i); n > 100 && (c > 100) == color {
				return
			}
		}
		t.Errorf("row %d has %d pixels, %d colored; want it drawn, colored %v", i, n, c, color)
	}
	drawn(0, false)

	// Text on its way: an emoji's place stays empty, monospace text is
	// drawn with the font at hand.
	p.Click(100, 400)
	want("Inter latin", "Noto Color Emoji")
	time.Sleep(300 * time.Millisecond)
	if n, _ := ink(1); n != 0 {
		t.Errorf("%d pixels where the emoji will be, want none", n)
	}
	p.Click(100, 400)
	want("Inter latin", "Noto Color Emoji", "JetBrains Mono latin")
	drawn(2, false)
	close(hold)
	drawn(1, true)

	p.Click(100, 400) // the app's own file
	want("Inter latin", "Noto Color Emoji", "JetBrains Mono latin", "mine")
	drawn(3, false)
	p.Click(100, 400)
	want("Inter latin", "Noto Color Emoji", "JetBrains Mono latin", "mine", "Noto Sans Arabic")
	drawn(4, false)
	if es := append(p.Errors(), p.Console()...); len(es) > 0 {
		t.Errorf("the page says %q", es)
	}
}
