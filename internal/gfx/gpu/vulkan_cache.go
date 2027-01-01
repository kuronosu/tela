//go:build !telacpu && (linux || windows) && (amd64 || arm64)

package gpu

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The compiled pipelines, kept on disk (Config.CacheDir): a file per device,
// which every program of Tela shares.
//
// A driver compiles the quad's shader in 0.7 s (NVIDIA) to 1.6 s (Mesa) for
// each of its two pipelines. Both keep what they compiled, but NVIDIA's by
// the name of the program: without a file, each new application, and each
// new binary of tela dev, compiles again what the one before did.
//
// The file is written whole and renamed, so two processes that write it at
// once leave the one of either. Whatever is wrong with it costs a
// compilation, never an error.

// pipelineMagic starts a file, followed by the SHA-256 of the data and the
// data, as the driver gave it. The driver checks that the data is its own,
// but not that it is whole.
const pipelineMagic = "tela pipelines 1\n"

// maxPipelines bounds the data of a file: a cache that grew past it, with the
// shaders of many versions, starts again. Those of one take 0.1 to 0.6 MB.
const maxPipelines = 16 << 20

// pipelineHeader is the size of the header of a driver's data. Mesa's lavapipe,
// which keeps nothing, gives less.
const pipelineHeader = 32

// pipelineFile returns the path of the device's file, "" for none.
func (d *vkDevice) pipelineFile() string {
	if d.cacheDir == "" {
		return ""
	}
	return filepath.Join(d.cacheDir, fmt.Sprintf("pipelines-%04x-%04x", d.info.VendorID, d.info.DeviceID))
}

// loadPipelines makes d.compiled from the device's file, and returns its
// data, nil without one.
func (d *vkDevice) loadPipelines() []byte {
	file := d.pipelineFile()
	if file == "" {
		return nil
	}
	data, _ := os.ReadFile(file)
	if data = checkPipelines(data); len(data) > maxPipelines {
		data = nil
	}
	var err error
	if d.compiled, err = d.dev.CreatePipelineCache(data); err != nil && data != nil {
		data = nil
		d.compiled, err = d.dev.CreatePipelineCache(nil)
	}
	if err != nil {
		d.compiled = 0
	}
	return data
}

// keepPipelines writes the device's file when the driver compiled something
// that before, the data of the file, lacks. d.compiled is not used again.
func (d *vkDevice) keepPipelines(before []byte) {
	if d.compiled == 0 {
		return
	}
	data, err := d.dev.GetPipelineCacheData(d.compiled)
	d.dev.DestroyPipelineCache(d.compiled)
	d.compiled = 0
	// The header names the driver: an update of it compiles all again.
	if err != nil || len(data) < pipelineHeader || len(data) == len(before) && bytes.Equal(data[:pipelineHeader], before[:pipelineHeader]) {
		return
	}
	writePipelines(d.pipelineFile(), data)
}

// checkPipelines returns the data of a file, nil when it is not whole.
func checkPipelines(file []byte) []byte {
	rest, ok := bytes.CutPrefix(file, []byte(pipelineMagic))
	if !ok || len(rest) <= sha256.Size {
		return nil
	}
	data := rest[sha256.Size:]
	if sum := sha256.Sum256(data); !bytes.Equal(sum[:], rest[:sha256.Size]) {
		return nil
	}
	return data
}

// writePipelines writes a file with data. An error leaves the one there was.
func writePipelines(file string, data []byte) {
	dir := filepath.Dir(file)
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	// What a program that ended while it wrote left.
	files, _ := os.ReadDir(dir)
	for _, e := range files {
		if i, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), "tmp-") && time.Since(i.ModTime()) > time.Hour {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	f, err := os.CreateTemp(dir, "tmp-*")
	if err != nil {
		return
	}
	sum := sha256.Sum256(data)
	for _, b := range [][]byte{[]byte(pipelineMagic), sum[:], data} {
		if err == nil {
			_, err = f.Write(b)
		}
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		os.Remove(f.Name())
	}
}
