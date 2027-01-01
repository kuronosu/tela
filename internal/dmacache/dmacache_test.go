//go:build linux

package dmacache

import (
	"bytes"
	"os"
	"testing"
)

func TestExporter(t *testing.T) {
	for info, want := range map[string]string{
		"pos:\t0\nflags:\t02000002\nmnt_id:\t16\nino:\t344\nsize:\t8298496\ncount:\t3\nexp_name:\ti915\n": "i915",
		"size:\t4096\nexp_name:\tdrm\nname:\ti915\n":                                                      "drm",
		"pos:\t0\nflags:\t02\nmnt_id:\t16\nino:\t2\n":                                                     "",
		"": "",
	} {
		if got := exporter([]byte(info)); got != want {
			t.Errorf("exporter(%q) = %q, want %q", info, got, want)
		}
	}
	f, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if Incoherent(int(f.Fd())) || Incoherent(-1) {
		t.Error("a file, or none, is a dma-buf of i915")
	}
}

// TestFlush flushes ranges that begin and end anywhere in a line: what the
// memory holds stays, and nothing faults at the edges of a page.
func TestFlush(t *testing.T) {
	t.Logf("the processor can flush: %v", canFlush)
	mem := make([]byte, 3*4096)
	for i := range mem {
		mem[i] = byte(i * 31)
	}
	want := bytes.Clone(mem)
	for _, r := range [][2]int{{0, 0}, {0, 1}, {63, 65}, {1, 4096}, {64, 128}, {4095, 4097}, {0, len(mem)}, {len(mem) - 1, len(mem)}} {
		Flush(mem[r[0]:r[1]])
	}
	Flush(nil)
	if !bytes.Equal(mem, want) {
		t.Error("the flush changed the memory")
	}
}
