package oauth

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

// The example values of RFC 9449 §4.1, §6.1 and §7.1.
func TestDPoPExamplesOfRFC9449(t *testing.T) {
	k := &dpopKey{x: "l8tFrhx-34tV3hRICRDY9zCkDlpBhF42UQUfWVAWBFs", y: "9VE4jf_Ok_o64zbTTlcuNJajHmt6v9TDVrU0CdvGRDA"}
	if got, want := k.thumbprint(), "0ZcOCORZNYy-DWpqq30jZyJGHTN0d2HglBV3uiguA4I"; got != want {
		t.Errorf("thumbprint = %s, want %s", got, want)
	}

	real, err := newDPoPKey()
	if err != nil {
		t.Fatal(err)
	}
	p, err := real.proof("GET", "https://resource.example.org/protectedresource", "", "Kz~8mXK1EalYznwH-LC-1fBAo.4Ljp~zsPE_NeO.gxU")
	if err != nil {
		t.Fatal(err)
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.Split(p, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	if got, want := c["ath"], "fUHyO2r2Z3DZ53EsNrWBb0xWXoaNy59IiKCAqksmQEo"; got != want {
		t.Errorf("ath = %v, want %s", got, want)
	}
}

func TestDPoPTargetURI(t *testing.T) {
	for _, tt := range []struct{ raw, host, want string }{
		{"https://api.example.com/a%2Fb?q=1#f", "", "https://api.example.com/a%2Fb"},
		{"https://me:pw@api.example.com", "", "https://api.example.com/"},
		{"https://10.0.0.1:8443/v1", "api.example.com", "https://api.example.com/v1"},
	} {
		u, err := url.Parse(tt.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := targetURI(u, tt.host); got != tt.want {
			t.Errorf("targetURI(%q, %q) = %q, want %q", tt.raw, tt.host, got, tt.want)
		}
	}
}
