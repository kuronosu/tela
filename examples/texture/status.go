package main

import (
	"fmt"
	"time"

	"github.com/kuronosu/tela"
)

// Status is what the window says of the frames.
type Status struct {
	// Device is what Tela draws with, Painter what the scene is drawn with,
	// and Note why that is not what was asked for.
	Device, Painter, Note string
	// Still is a picture that is drawn once (Demo.Still), without a loop;
	// Moving a scene that is not paused.
	Still, Moving bool
	// FPS is the frames shown per second, of a display that shows Refresh.
	FPS, Refresh float64
	// Size is what the texture is shown at, Width and Height are the
	// frames'.
	Size          tela.TextureSize
	Width, Height int
	// Draw is the CPU's time for a frame, and Age the time from its
	// submission to its presentation.
	Draw, Age      time.Duration
	Shown, Dropped uint64
}

// badge is the label over the scene.
func (s Status) badge() string {
	switch {
	case s.Still:
		return "Still"
	case !s.Moving:
		return "Paused"
	case s.FPS == 0:
		return "Starting" // nothing measured yet
	}
	return fmt.Sprintf("%.0f fps", s.FPS)
}

// painter is the line on what draws the scene.
func (s Status) painter() string {
	if s.Note == "" {
		return s.Painter
	}
	return s.Painter + ". " + s.Note
}

// frames is the line of numbers.
func (s Status) frames() string {
	if s.Size.Width == 0 {
		return ""
	}
	out := fmt.Sprintf("%d×%d", s.Width, s.Height)
	if s.Width != s.Size.Width || s.Height != s.Size.Height {
		out += fmt.Sprintf(" of %d×%d", s.Size.Width, s.Size.Height)
	}
	out += fmt.Sprintf(" at scale %g", s.Size.Scale)
	if !s.Moving {
		return out
	}
	if s.Refresh > 0 {
		out += fmt.Sprintf(", %.0f Hz", s.Refresh)
	}
	return out + fmt.Sprintf(", %.1f ms to draw, %.1f ms to the screen, %d shown, %d dropped", ms(s.Draw), ms(s.Age), s.Shown, s.Dropped)
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// reportEvery is how often the numbers change while the scene moves.
const reportEvery = 500 * time.Millisecond

// meter measures the frames between two reports.
type meter struct {
	tex   *tela.Texture
	start time.Time
	shown uint64
	drawn time.Duration
	n     int
}

func newMeter(tex *tela.Texture) *meter { return &meter{tex: tex} }

// frame counts a frame that took d to draw.
func (m *meter) frame(ft tela.FrameTime, d time.Duration) {
	if m.start.IsZero() {
		m.start = ft.Time
	}
	m.drawn += d
	m.n++
}

// due reports whether it is time to report. The first one is soon: what
// draws the scene is known by then.
func (m *meter) due(t time.Time) bool {
	return m.n == 1 && m.shown == 0 || !m.start.IsZero() && t.Sub(m.start) >= reportEvery
}

// status is the report, and starts the next one.
func (m *meter) status(dev tela.TextureDevice, p painter, note string, size tela.TextureSize, w, h int, ft tela.FrameTime, moving bool) Status {
	st := m.tex.Stats()
	s := Status{
		Device: deviceName(dev), Painter: p.about(), Note: note, Moving: moving, Size: size, Width: w, Height: h,
		Age: st.Age, Shown: st.Shown, Dropped: st.Dropped,
	}
	if ft.Refresh > 0 {
		s.Refresh = float64(time.Second) / float64(ft.Refresh)
	}
	if d := ft.Time.Sub(m.start); d > 0 {
		s.FPS = float64(st.Shown-m.shown) / d.Seconds()
	}
	if m.n > 0 {
		s.Draw = m.drawn / time.Duration(m.n)
	}
	*m = meter{tex: m.tex, start: ft.Time, shown: st.Shown}
	return s
}

// deviceName is what draws Tela's windows.
func deviceName(dev tela.TextureDevice) string {
	switch {
	case dev.Name == "":
		return "the CPU"
	case dev.RenderNode != "":
		return dev.Name + " (" + dev.RenderNode + ")"
	}
	return dev.Name
}
