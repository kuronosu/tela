package audiotoolbox

import (
	"encoding/hex"
	"testing"
)

// The cookie is the body of the esds box that ffmpeg writes, but for the bit
// rates and the empty descriptor after it.
func TestCookie(t *testing.T) {
	const want = "038080801c" + "000000" + "0480808014" + "4015" + "0000000000000000000000" + "0580808002" + "1210"
	if got := hex.EncodeToString(cookie([]byte{0x12, 0x10})); got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
