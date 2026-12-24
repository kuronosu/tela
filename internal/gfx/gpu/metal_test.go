package gpu

import (
	"crypto/sha256"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestMetalShaders checks that the Metal shaders are those of the SPIR-V
// beside them, and that each reads its buffers and textures where the device
// binds them (metal.sh, metal_layout.go).
func TestMetalShaders(t *testing.T) {
	buffers := map[string]int{"instances": mslInstances, "segments": mslSegments, "taps": mslTaps, "edges": mslEdges, "target": mslTarget}
	textures := map[string]int{"image": mslImage, "source": mslImage, "layerMask": mslMask, "content": mslMask, "backdrop": mslBackdrop,
		"coverage": mslAtlas + AtlasCoverage, "sprites": mslAtlas + AtlasColor, "ramps": mslRamps}
	wants := map[string]string{
		"quad.vert":   "instances target",
		"quad.frag":   "instances target segments edges image layerMask ramps backdrop coverage sprites",
		"plain.frag":  "instances target image",
		"filter.frag": "instances target taps source content",
	}
	binding := regexp.MustCompile(`(\w+) \[\[(buffer|texture|sampler)\((\d+)\)\]\]`)
	for name, want := range wants {
		spv, err := os.ReadFile("shaders/" + name + ".spv")
		if err != nil {
			t.Fatal(err)
		}
		src, err := os.ReadFile("shaders/" + name + ".metal")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), fmt.Sprintf("// sha256 %x\n", sha256.Sum256(spv))) {
			t.Errorf("%s.metal is not made from %s.spv: run shaders/metal.sh", name, name)
		}
		if strings.Contains(string(src), "fast::") {
			t.Errorf("%s.metal calls a function of fast::", name)
		}
		var got []string
		for _, m := range binding.FindAllStringSubmatch(string(src), -1) {
			table := buffers
			if m[2] != "buffer" {
				table = textures
			}
			if at, ok := table[m[1]]; !ok || strconv.Itoa(at) != m[3] || m[2] == "sampler" {
				t.Errorf("%s.metal: %s, which the device binds at %d", name, m[0], at)
			}
			got = append(got, m[1])
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%s.metal reads %q, want %q", name, s, want)
		}
	}
}

// TestStaging checks the blocks of the memory shared with the GPU: apart,
// aligned, and used again only once their submission is done.
func TestStaging(t *testing.T) {
	made, freed := 0, 0
	s := staging{
		make: func(n int) (uintptr, []byte) { made++; return uintptr(made), make([]byte, n) },
		free: func(uintptr) { freed++ },
	}
	block := func(n int) (uintptr, int) {
		t.Helper()
		buf, at, mem, ok := s.block(n)
		if !ok || len(mem) != n || at%stagingAlign != 0 {
			t.Fatalf("block(%d): %d bytes at %d, %v", n, len(mem), at, ok)
		}
		return buf, at
	}
	a, at := block(100)
	if b, bt := block(stagingSize - 256); b != a || at != 0 || bt != 256 {
		t.Errorf("the second block is at %d of the buffer %d", bt, b)
	}
	if b, bt := block(1); b == a || bt != 0 {
		t.Errorf("a block past the end of its buffer: at %d of %d", bt, b)
	}
	flight := s.take()
	if len(flight) != 2 {
		t.Fatalf("%d buffers submitted, want 2", len(flight))
	}
	if b, _ := block(1); b == flight[0].id || b == flight[1].id {
		t.Error("a buffer the GPU may still read was used again")
	}
	s.give(flight)
	s.give(s.take())
	before := made
	block(stagingSize)
	block(stagingSize)
	block(stagingSize)
	if made != before {
		t.Errorf("%d buffers made with three to spare", made-before)
	}
	block(stagingSpare + 1)
	s.give(s.take())
	if freed != 1 || len(s.spare) != 3 {
		t.Errorf("%d buffers freed and %d kept: only the one past stagingSpare goes at once", freed, len(s.spare))
	}
	if s.drop(); freed != made {
		t.Errorf("%d of %d buffers freed", freed, made)
	}
	s.make = func(int) (uintptr, []byte) { return 0, nil }
	if _, _, _, ok := s.block(1); ok {
		t.Error("a block without memory")
	}
}
