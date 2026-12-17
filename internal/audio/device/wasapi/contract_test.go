package wasapi

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device/devicetest"
)

func TestContract(t *testing.T) {
	devicetest.Run(t, func(t *testing.T, name string, f func(*testing.T, *devicetest.Bench)) {
		t.Run(name, func(t *testing.T) {
			w, d := newWorld(t)
			ids := []string{"speakers"}
			f(t, &devicetest.Bench{
				Driver: d,
				Pass: func(by time.Duration) {
					w.advance(t, d, by)
					d.mu.Lock()
					watched := len(d.watchers) > 0
					d.mu.Unlock()
					if watched {
						time.Sleep(by) // the changes are gathered in real time
					}
				},
				Heard: func() (b []float32) {
					w.mu.Lock()
					defer w.mu.Unlock()
					for _, e := range w.ever {
						if !e.input {
							b = append(b, e.played...)
						}
					}
					return b
				},
				Plug: func() {
					ids = append(ids, "headphones")
					w.add("headphones", false)
					w.makeDefault("headphones", false)
				},
				Unplug: func() {
					for _, id := range ids {
						w.unplug(id)
					}
				},
				Microphone: func() { w.add("microphone", true) },
			})
		})
	})
}
