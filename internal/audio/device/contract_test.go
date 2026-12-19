package device_test

import (
	"testing"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/audio/device/devicetest"
	"github.com/kuronosu/tela/internal/audio/pcm"
)

func TestContract(t *testing.T) {
	devicetest.Run(t, func(t *testing.T, name string, f func(*testing.T, *devicetest.Bench)) {
		t.Run(name, func(t *testing.T) {
			d := device.NewFake()
			d.RemoveDevice("microphone")
			d.SetLatency(100 * time.Millisecond) // it does not go by what a stream asks for
			ids := []string{"speakers"}
			f(t, &devicetest.Bench{
				Driver: d,
				Pass:   d.Advance,
				Heard: func() []float32 {
					all := d.Opened()
					return all[len(all)-1].Heard()
				},
				Plug: func() {
					ids = append(ids, "headphones")
					d.AddDevice(device.Info{ID: "headphones", Default: true, Format: pcm.Format{Rate: 48000, Channels: 2}})
				},
				Unplug: func() {
					for _, id := range ids {
						d.RemoveDevice(id)
					}
				},
				Microphone: func() {
					d.AddDevice(device.Info{ID: "microphone", Input: true, Format: pcm.Format{Rate: 48000, Channels: 1}})
				},
			})
			d.Close()
			if n := len(d.Streams()); n != 0 {
				t.Errorf("%d streams are left", n)
			}
		})
	})
}
