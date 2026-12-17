//go:build (darwin || linux) && (amd64 || arm64)

package coreaudio

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/kuronosu/tela/internal/audio/device/devicetest"
)

func TestContract(t *testing.T) {
	devicetest.Run(t, func(t *testing.T, name string, f func(*testing.T, *devicetest.Bench)) {
		t.Run(name, func(t *testing.T) {
			script(t, func(t *testing.T, m *fakeMac, d *Driver) {
				m.add(speakers, false, true)
				ids := []uint32{speakers.id}
				f(t, &devicetest.Bench{
					Driver: d,
					Pass:   func(by time.Duration) { time.Sleep(by); synctest.Wait() },
					Heard: func() (b []float32) {
						m.mu.Lock()
						defer m.mu.Unlock()
						for _, u := range m.ever {
							if !u.cfg.input {
								u.mu.Lock()
								b = append(b, u.heard...)
								u.mu.Unlock()
							}
						}
						return b
					},
					Plug: func() {
						headphones := usb
						headphones.rate = speakers.rate
						ids = append(ids, headphones.id)
						m.add(headphones, false, true)
					},
					Unplug: func() {
						for _, id := range ids {
							m.remove(id)
						}
					},
					Microphone: func() { m.add(mic, true, true) },
				})
			})
		})
	})
}
