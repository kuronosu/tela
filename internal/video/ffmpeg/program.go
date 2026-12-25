// Package ffmpeg decodes H.264, HEVC, VP8, VP9, AV1 and AAC on Linux with the ffmpeg program that is
// installed (ADR-416). Linux has no decoder of the system, and a library in C would make
// every program of Tela a dynamic one, so each decoder is a process that reads packets
// from a pipe and writes pictures or samples to another. It gets nothing else: no file, no
// network, no shell, and nothing of a file among its arguments.
//
// A program that opens no such file runs nothing.
package ffmpeg

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/kuronosu/tela/internal/video/media"
)

// decoders are those of each codec that are used, the best one first. The others that an
// ffmpeg may have are for one kind of hardware each, and so is its own of AV1.
var decoders = map[media.Codec][]string{
	media.H264: {"h264", "libopenh264"},
	media.HEVC: {"hevc"},
	media.VP8:  {"vp8", "libvpx"},
	media.VP9:  {"vp9", "libvpx-vp9"},
	media.AV1:  {"libdav1d", "libaom-av1"},
	media.AAC:  {"aac", "libfdk_aac"},
}

// program is an ffmpeg.
type program struct {
	path string
	env  []string
	has  map[string]bool // its decoders
	// major is the version of its libavcodec: a build from Git has no other number.
	major, minor int
}

var installed struct {
	sync.Mutex
	path string
	p    *program
}

// find returns the program of the PATH. It asks the one that it finds what it has, once.
func find() (*program, error) {
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, media.ErrPlatform{Why: "install ffmpeg, which plays H.264, HEVC, VP8, VP9, AV1 and AAC on Linux"}
	}
	installed.Lock()
	defer installed.Unlock()
	if installed.p != nil && installed.path == path {
		return installed.p, nil
	}
	p, err := ask(path)
	if err != nil {
		return nil, media.ErrPlatform{Why: fmt.Sprintf("the ffmpeg that is installed does not run (%v)", err)}
	}
	installed.path, installed.p = path, p
	return p, nil
}

func ask(path string) (*program, error) {
	p := &program{path: path, has: map[string]bool{}}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "FFREPORT=") { // it would write a log to a file
			p.env = append(p.env, v)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-nostdin", "-decoders")
	cmd.Env = p.env
	var banner tail
	cmd.Stderr = &banner
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, banner.last())
	}
	for line := range strings.Lines(string(out)) {
		if f := strings.Fields(line); len(f) > 1 {
			p.has[f[1]] = true
		}
	}
	if _, v, ok := bytes.Cut(banner.b, []byte("libavcodec")); ok { // "libavcodec     62. 11.100 / …"
		_, _ = fmt.Sscanf(string(v), "%d.%d.", &p.major, &p.minor)
	}
	return p, nil
}

// decoder returns the program and the name of its decoder of a codec.
func decoder(c media.Codec) (*program, string, error) {
	p, err := find()
	if err != nil {
		return nil, "", err
	}
	if p.major < 58 || p.major == 58 && p.minor < 134 {
		return nil, "", media.ErrPlatform{Why: "the ffmpeg that is installed is older than 4.4: install another"}
	}
	for _, name := range decoders[c] {
		if p.has[name] {
			return p, name, nil
		}
	}
	if c == media.AV1 {
		return nil, "", media.ErrPlatform{Why: "the ffmpeg that is installed decodes AV1 with a GPU or not at all: install one built with libdav1d"}
	}
	return nil, "", media.ErrPlatform{Why: fmt.Sprintf("the ffmpeg that is installed was built without a decoder of %v: install a complete one (Fedora's is in RPM Fusion)", c)}
}

// args are those of a process for a track, whose decoder has these options.
func (p *program) args(decoder string, in, out []string) []string {
	a := []string{"-nostdin", "-hide_banner", "-loglevel", "error",
		"-nostats", "-stats_period", "3600", // it wakes up for them, though it shows none
		"-copyts", "-filter_threads", "1",
		// The track says all, so it has nothing to look for in the first packets. (With
		// nobuffer it would lose those that it looks at.)
		"-probesize", "32", "-analyzeduration", "0",
		"-protocol_whitelist", "pipe", "-f", "matroska", "-c", decoder}
	a = append(append(a, in...), "-i", "pipe:0", "-map", "0:0")
	return append(append(a, out...), "-f", "nut", "-write_index", "0", "-flush_packets", "1", "pipe:1")
}

// tail keeps the end of what a program says.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, b...)
	if n := len(t.b) - 8<<10; n > 0 {
		t.b = append(t.b[:0], t.b[n:]...)
	}
	return len(b), nil
}

// last is its last line.
func (t *tail) last() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := bytes.TrimSpace(t.b)
	b = b[bytes.LastIndexByte(b, '\n')+1:]
	return string(b[:min(len(b), 300)])
}

var (
	errStuck = errors.New("ffmpeg does not answer")
	errEnded = errors.New("ffmpeg ended")
)
