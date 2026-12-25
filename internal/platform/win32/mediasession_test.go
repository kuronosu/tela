package win32

import (
	"testing"

	"github.com/kuronosu/tela/internal/platform"
)

// The handlers' IDs are derived from their signatures, and the ones of the
// constants must agree (with the header's too).
func TestMediaHandlerIIDs(t *testing.T) {
	handler := func(argsClass, argsIID string) string {
		return "pinterface({" + iidStrTypedEventHandler + "};rc(" + mediaControlsRuntimeClass + ";{" + iidStrMediaControls + "});rc(" + argsClass + ";{" + argsIID + "}))"
	}
	for _, h := range []struct{ event, args, argsIID, iid string }{
		{"ButtonPressed", mediaButtonArgsRuntimeClass, iidStrMediaButtonArgs, iidStrMediaButtonHandler},
		{"PlaybackPositionChangeRequested", mediaPositionArgsRuntimeClass, iidStrMediaPositionArgs, iidStrMediaPositionHandler},
		{"ShuffleEnabledChangeRequested", mediaShuffleArgsRuntimeClass, iidStrMediaShuffleArgs, iidStrMediaShuffleHandler},
		{"AutoRepeatModeChangeRequested", mediaRepeatArgsRuntimeClass, iidStrMediaRepeatArgs, iidStrMediaRepeatHandler},
	} {
		if got := pinterfaceIID(handler(h.args, h.argsIID)); got != h.iid {
			t.Errorf("the %s handler's IID is %s, want %s", h.event, got, h.iid)
		}
	}
}

func TestMediaButtons(t *testing.T) {
	seen := map[int]bool{}
	for _, b := range mediaButtons {
		if seen[b.vtPut] || b.can&b.action == 0 {
			t.Errorf("button %d: method %d, action %v, enabled by %v", b.button, b.vtPut, b.action, b.can)
		}
		seen[b.vtPut] = true
	}
	if len(mediaPlaybackStatus) != int(platform.MediaPlaying)+1 {
		t.Errorf("%d statuses", len(mediaPlaybackStatus))
	}
}
