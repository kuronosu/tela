//go:build !android

package ffmpeg

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/video/container/matroska"
	"github.com/kuronosu/tela/internal/video/media"
)

// The fake programs are this one, under the name of ffmpeg in a folder with the name of
// what it does.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == "ffmpeg" {
		fake(filepath.Base(filepath.Dir(os.Args[0])))
	}
	if filepath.Base(os.Args[0]) == "app" {
		app()
	}
	os.Exit(m.Run())
}

func fake(what string) {
	if os.Args[len(os.Args)-1] == "-decoders" {
		version, list := "61. 19.101", " VFS..D h264 H.264\n V....D hevc HEVC\n VFS..D vp8 VP8\n V....D av1 AV1\n V..... libaom-av1 AV1\n V..... libdav1d AV1\n A....D aac AAC\n"
		switch what {
		case "old":
			version = "58. 91.100"
		case "partial":
			list = " V..... libopenh264 H.264\n A..... libfdk_aac AAC\n V..... libvpx VP8\n V..... libvpx-vp9 VP9\n V....D av1 AV1\n"
		case "broken":
			fmt.Fprintln(os.Stderr, "error while loading shared libraries")
			os.Exit(127)
		}
		fmt.Fprintf(os.Stderr, "ffmpeg version x\n  libavutil      59. 39.100 / 59. 39.100\n  libavcodec     %s / %[1]s\n", version)
		fmt.Print("Decoders:\n ------\n", list)
		os.Exit(0)
	}
	switch what {
	case "stuck":
		time.Sleep(time.Minute)
	case "mute":
		_, _ = io.Copy(io.Discard, os.Stdin)
	case "refuses":
		fmt.Fprintln(os.Stderr, "something\nUnrecognized option 'x'.")
		os.Exit(1)
	case "garbage":
		os.Stdout.Write(bytes.Repeat([]byte("Not what was asked. "), 1000))
		_, _ = io.Copy(io.Discard, os.Stdin)
	}
	os.Exit(0)
}

// pretend makes a fake program the one of the PATH.
func pretend(t *testing.T, what string) {
	t.Helper()
	me, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), what)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(me, filepath.Join(dir, "ffmpeg")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
}

// What there is to install is in the error, which is one of a system without a decoder.
func TestProgram(t *testing.T) {
	for _, c := range []struct {
		what, says string
		codec      media.Codec
		name       string
	}{
		{"none", "install ffmpeg", media.H264, ""},
		{"old", "older than 4.4", media.AAC, ""},
		{"broken", "error while loading shared libraries", media.H264, ""},
		{"partial", "without a decoder of H.265", media.HEVC, ""},
		{"partial", "", media.H264, "libopenh264"},
		{"partial", "", media.AAC, "libfdk_aac"},
		{"partial", "", media.VP8, "libvpx"},
		{"partial", "", media.VP9, "libvpx-vp9"},
		{"partial", "with a GPU or not at all: install one built with libdav1d", media.AV1, ""},
		{"none", "install ffmpeg", media.VP9, ""},
		{"whole", "", media.VP8, "vp8"},
		{"whole", "", media.AV1, "libdav1d"},
		{"whole", "", media.H264, "h264"},
		{"whole", "", media.HEVC, "hevc"},
	} {
		t.Run(c.what+" "+c.codec.String(), func(t *testing.T) {
			if c.what == "none" {
				t.Setenv("PATH", t.TempDir())
			} else {
				pretend(t, c.what)
			}
			_, name, err := decoder(c.codec)
			if c.says == "" {
				if name != c.name || err != nil {
					t.Errorf("%q, %v", name, err)
				}
				return
			}
			var why media.ErrPlatform
			if !errors.Is(err, media.ErrUnsupported) || !errors.As(err, &why) || !strings.Contains(why.Why, c.says) {
				t.Errorf("%v", err)
			}
		})
	}
}

// A program that does not do what ffmpeg does is an error soon, and never a wait without
// end, and nothing of it is left.
func TestFakes(t *testing.T) {
	for what, want := range map[string]string{
		"stuck":   "ffmpeg does not answer",
		"refuses": "ffmpeg ended: Unrecognized option 'x'.",
		"garbage": errNUT.Error(),
		"mute":    "",
	} {
		t.Run(what, func(t *testing.T) {
			pretend(t, what)
			v, ps := clip(t, "h264-high.mp4")
			if what == "stuck" {
				defer func(d time.Duration) { limit = d }(limit)
				limit = 300 * time.Millisecond
			}
			var err error
			var process *process
			for _, p := range ps {
				if _, err = v.Decode(p.at, p.data); err != nil {
					break
				}
				process = v.p
			}
			if err == nil {
				_, err = v.Flush()
			}
			if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
				t.Errorf("%v, want %q", err, want)
			}
			v.Close()
			if process != nil {
				ends(t, process)
			}
		})
	}
}

func ends(t *testing.T, s *process) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Error("the process did not end")
	}
}

// It may be closed whatever it does, also while a packet that does not fit in the pipe
// is being written.
func TestCloseStuck(t *testing.T) {
	pretend(t, "stuck")
	v, ps := clip(t, "h264-high.mp4")
	if _, err := v.Decode(ps[0].at, make([]byte, 4<<20)); err != nil {
		t.Fatal(err)
	}
	s := v.p
	v.Close()
	ends(t, s)
	v.Close()
}

// The ffmpeg of the PATH may be a script that runs another: that one ends too, also when
// nobody reads what it writes.
func TestCloseWrapper(t *testing.T) {
	need(t, media.H264)
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), fmt.Appendf(nil, "#!/bin/sh\n%q \"$@\"\nexit $?\n", path), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	v, ps := clip(t, "h264-high.mp4")
	if _, err := v.Decode(ps[0].at, ps[0].data); err != nil {
		t.Fatal(err)
	}
	s := v.p
	for n := range int64(200) { // more than a pipe holds
		for _, p := range ps {
			s.send(p.at+(n+1)*gap, false, p.data)
		}
	}
	time.Sleep(200 * time.Millisecond)
	v.Close()
	ends(t, s)
}

// One that dies is an error, and the next packet starts another.
func TestKilled(t *testing.T) {
	need(t, media.H264)
	v, ps := clip(t, "h264-high.mp4")
	defer v.Close()
	var err error
	for i, p := range ps {
		if i == 10 {
			if err := v.p.cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			<-v.p.done
		}
		if _, err = v.Decode(p.at, p.data); err != nil {
			break
		}
	}
	if !errors.Is(err, errEnded) || !strings.Contains(err.Error(), "killed") {
		t.Errorf("%v", err)
	}
	n := 0
	for _, p := range ps {
		out, err := v.Decode(p.at, p.data)
		if err != nil {
			t.Fatal(err)
		}
		n += len(out)
	}
	out, err := v.Flush()
	if n += len(out); n != len(ps) || err != nil {
		t.Errorf("%d pictures of %d, %v", n, len(ps), err)
	}
}

// A picture of another size than the parameters say is no picture.
func TestWrongSize(t *testing.T) {
	v := &video{sent: []sent{{at: 7, width: 4, height: 4}, {at: 8, width: 4, height: 4}}}
	v.stream.Codec = media.H264
	all, err := v.pictures([]output{{at: 7, data: make([]byte, 24)}, {at: 8, data: make([]byte, 25)}}, nil)
	if len(all) != 1 || err == nil {
		t.Errorf("%d pictures, %v", len(all), err)
	}
}

// app is a program that plays, says which process decodes for it, and waits.
func app() {
	p, name, err := decoder(media.H264)
	if err != nil {
		panic(err)
	}
	v := &video{program: p, name: name, threads: 1}
	b, _ := os.ReadFile(os.Args[1])
	d, err := matroska.Open(bytes.NewReader(b))
	if err != nil {
		panic(err)
	}
	v.stream.Codec, v.stream.Box = media.H264, d.Tracks()[0].CodecPrivate
	if err := v.start(); err != nil {
		panic(err)
	}
	fmt.Println(v.p.cmd.Process.Pid)
	time.Sleep(time.Minute)
}

// An app that is killed leaves no process behind.
func TestAppDies(t *testing.T) {
	need(t, media.H264)
	v, ps := clip(t, "h264-high.mp4")
	file := filepath.Join(t.TempDir(), "clip.mkv")
	in := input{codec: "V_MPEG4/ISO/AVC", private: v.stream.Box, width: 130, height: 74}
	if err := os.WriteFile(file, cluster(in.header(), 0, true, ps[0].data), 0o644); err != nil {
		t.Fatal(err)
	}
	me, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command(me, file)
	c.Args[0] = "app"
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	c.Process.Kill()
	c.Wait()
	pid, err2 := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || err2 != nil {
		t.Fatal(line, err, err2)
	}
	for range 500 {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if err != nil || strings.Contains(string(b), ") Z ") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	syscall.Kill(pid, syscall.SIGKILL)
	t.Error("ffmpeg goes on without its app")
}
