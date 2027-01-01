//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package gpu

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/vk"
)

// TestPipelineFile opens each device with a folder for its compiled shaders:
// the first one writes a file, the next one uses it and leaves it alone, and
// a damaged file is never given to the driver, but written again. Mesa's
// lavapipe gives back nothing of what it compiled: it has no file.
func TestPipelineFile(t *testing.T) {
	eachDevice(t, func(t *testing.T, dev Device) {
		d := dev.(*vkDevice)
		dir := filepath.Join(t.TempDir(), "tela", "gpu")
		file := (&vkDevice{cacheDir: dir, info: d.info}).pipelineFile()
		open := func() []byte {
			t.Helper()
			x, err := openVulkan(d.inst, d.info, dir)
			if err != nil {
				t.Fatal(err)
			}
			x.Close()
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		empty, err := d.dev.CreatePipelineCache(nil)
		if err != nil {
			t.Fatal(err)
		}
		header, err := d.dev.GetPipelineCacheData(empty)
		d.dev.DestroyPipelineCache(empty)
		if err != nil {
			t.Fatal(err)
		}
		if len(header) < pipelineHeader {
			x, err := openVulkan(d.inst, d.info, dir)
			if err != nil {
				t.Fatal(err)
			}
			x.Close()
			if files, _ := os.ReadDir(dir); len(files) != 0 {
				t.Errorf("a cache without its header was kept: %v", files)
			}
			return
		}
		// The driver may tell of what it took from its own cache apart from
		// what it compiled: two rounds are enough for it to settle.
		open()
		open()
		data := open()
		if checkPipelines(data) == nil {
			t.Fatalf("a file of %d bytes that is not whole", len(data))
		}
		before, _ := os.Stat(file)
		open()
		if after, _ := os.Stat(file); !os.SameFile(before, after) {
			t.Error("the file was written again, and nothing was compiled")
		}
		cut := data[:len(data)-5]
		flipped := bytes.Clone(data)
		flipped[len(flipped)/2] ^= 0xff
		for name, bad := range map[string][]byte{"cut": cut, "flipped": flipped, "empty": nil, "other": []byte("not ours at all, whatever its length is, so it is not read")} {
			if checkPipelines(bad) != nil {
				t.Errorf("%s: the data would be given to the driver", name)
			}
			if err := os.WriteFile(file, bad, 0o600); err != nil {
				t.Fatal(err)
			}
			if checkPipelines(open()) == nil {
				t.Errorf("%s: the file was not written again", name)
			}
		}
		if left, _ := filepath.Glob(filepath.Join(dir, "tmp-*")); len(left) != 0 {
			t.Errorf("temporary files left: %q", left)
		}

		// A folder that cannot be made costs nothing but the file.
		blocked := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocked, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		x, err := openVulkan(d.inst, d.info, filepath.Join(blocked, "gpu"))
		if err != nil {
			t.Fatalf("a cache folder that cannot be made: %v", err)
		}
		x.Close()
	})
}

// TestPipelineFileLeft: a write removes what one that never ended left long
// ago, and not the file that another program is writing.
func TestPipelineFileLeft(t *testing.T) {
	dir := t.TempDir()
	for name, age := range map[string]time.Duration{"tmp-1": 2 * time.Hour, "tmp-2": time.Minute, "pipelines-1-1": 2 * time.Hour} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, time.Time{}, time.Now().Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	writePipelines(filepath.Join(dir, "pipelines-2-2"), []byte("data"))
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	for i := range files {
		files[i] = filepath.Base(files[i])
	}
	if want := []string{"pipelines-1-1", "pipelines-2-2", "tmp-2"}; !slices.Equal(files, want) {
		t.Errorf("the folder has %q, want %q", files, want)
	}
}

// TestDriver loads the driver and ends it without a device, and refuses a
// device that is not there.
func TestDriver(t *testing.T) {
	if err := vk.Load(); err != nil {
		t.Skipf("Vulkan is not available: %v", err)
	}
	Load(Config{}).Close()
	if dev, err := Load(Config{}).Open(Config{Device: "no such device"}); err == nil {
		dev.Close()
		t.Error("a device that does not exist was opened")
	}
}
