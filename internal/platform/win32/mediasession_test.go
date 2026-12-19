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
	if got := pinterfaceIID(handler(mediaButtonArgsRuntimeClass, iidStrMediaButtonArgs)); got != iidStrMediaButtonHandler {
		t.Errorf("the ButtonPressed handler's IID is %s, want %s", got, iidStrMediaButtonHandler)
	}
	if got := pinterfaceIID(handler(mediaPositionArgsRuntimeClass, iidStrMediaPositionArgs)); got != iidStrMediaPositionHandler {
		t.Errorf("the PlaybackPositionChangeRequested handler's IID is %s, want %s", got, iidStrMediaPositionHandler)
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
