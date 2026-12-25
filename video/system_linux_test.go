package video_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	sysaac "github.com/kuronosu/tela/internal/video/aac"
	"github.com/kuronosu/tela/internal/video/ffmpeg"
	"github.com/kuronosu/tela/internal/video/media"
	"github.com/kuronosu/tela/video"
)

const h264aac = "../internal/video/aac/testdata/h264-aac.mp4"

// withSystem gives the test the decoders of the ffmpeg that is installed, if there is one.
func withSystem(t *testing.T) {
	c, err := ffmpeg.Sound(sysaac.Params{Config: []byte{0x11, 0x90}, Object: 2, Rate: 48000, Channels: 2, CoreRate: 48000})
	if errors.Is(err, media.ErrUnsupported) {
		t.Skip(err)
	} else if err != nil {
		t.Fatal(err)
	}
	c.Close()
	media.SetPlatform(ffmpeg.Video())
	sysaac.SetSystem(ffmpeg.Sound)
	t.Cleanup(func() {
		media.SetPlatform(nil)
		sysaac.SetSystem(nil)
	})
}

// processes are those of ffmpeg that this program runs.
func processes(t *testing.T) (pids []int) {
	t.Helper()
	all, err := filepath.Glob("/proc/[0-9]*/stat")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range all {
		b, _ := os.ReadFile(path)
		if f := strings.Fields(string(b)); len(f) > 3 && f[1] == "(ffmpeg)" && f[2] != "Z" && f[3] == strconv.Itoa(os.Getpid()) {
			pid, _ := strconv.Atoi(f[0])
			pids = append(pids, pid)
		}
	}
	return pids
}

// noProcesses waits until those that were closed end.
func noProcesses(t *testing.T) {
	t.Helper()
	for range 200 {
		if len(processes(t)) == 0 {
			return
		}
		time.Sleep(10 * ms)
	}
	t.Errorf("%d processes are left", len(processes(t)))
}

// The picture follows the sound around the loop, after seeks, and after ffmpeg dies.
func TestSystemPlayer(t *testing.T) {
	withSystem(t)
	c := mount(t, file(t, h264aac), []video.PlayerOption{video.Loop(true)})
	if err := c.Err.Get(); err != nil {
		t.Fatal(err)
	}
	if got := c.shown(t); got != 0 {
		t.Errorf("before Play: frame %d", got)
	}
	c.Play()
	for range 14 {
		c.app.Advance(220 * ms)
		if at := c.Time(); at < 1980*ms { // the first frame may be on screen already
			c.expectFrame(t, "playing", at)
		}
	}
	for _, at := range []float64{1.55, 0.35, 1, 1.85} {
		c.Seek(at)
		c.app.Advance(100 * ms)
		c.expectFrame(t, "a seek", c.Time())
	}
	c.Seek(0.1)
	c.app.Advance(100 * ms)
	pids := processes(t)
	if len(pids) == 0 {
		t.Error("no process decodes")
	}
	for _, pid := range pids {
		if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
			t.Error(err)
		}
	}
	for range 6 {
		c.app.Advance(200 * ms)
		c.expectFrame(t, "after ffmpeg died", c.Time())
	}
	c.Pause()
	c.app.Advance(50 * ms)
	c.app.ExpectIdle()
	if err := errors.Join(c.errs...); err != nil {
		t.Error(err)
	}
	if sounds := c.app.Audio().Sounds(); len(sounds) != 1 || sounds[0].Format.Rate != 44100 || sounds[0].Format.Channels != 2 || sounds[0].Peak() < 0.4 {
		t.Errorf("%d sounds", len(sounds))
	}
	c.show.Set(false)
	c.app.Advance(50 * ms)
	noProcesses(t)
}

// Two play at once, and one becomes another file, which needs no process.
func TestSystemTwoPlayers(t *testing.T) {
	withSystem(t)
	a, b := mount(t, file(t, h264aac), nil), mount(t, file(t, h264), nil)
	a.Play()
	b.Play()
	for range 4 {
		a.app.Advance(200 * ms)
		b.app.Advance(200 * ms)
		a.expectFrame(t, "the first", a.Time())
		b.expectFrame(t, "the second", b.Time())
	}
	a.setSrc.Set(file(t, webm))
	a.app.Advance(100 * ms)
	b.app.Advance(400 * ms)
	b.expectFrame(t, "the second alone", b.Time())
	b.show.Set(false)
	b.app.Advance(50 * ms)
	if err := errors.Join(append(a.errs, b.errs...)...); err != nil {
		t.Error(err)
	}
	noProcesses(t)
}

// One that ffmpeg decodes is turned once, though its stream asks for it too.
func TestSystemTurned(t *testing.T) {
	withSystem(t)
	data, err := os.ReadFile("../internal/video/sysdec/testdata/h264-turned.mp4")
	if err != nil {
		t.Fatal(err)
	}
	expectTurned(t, data, 350*time.Millisecond)
}
