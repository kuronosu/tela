package platform

import (
	"slices"
	"testing"
)

func TestCheckLocation(t *testing.T) {
	for _, ok := range []string{"/", "/a/b?q=1#h", "/%20", "/ñ"} {
		CheckLocation("Push", ok)
	}
	for _, bad := range []string{"", "a", "//host/x", `/\host`, "https://x/", "/a\nb", "/\xff"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("CheckLocation(%q) did not panic", bad)
				}
			}()
			CheckLocation("Push", bad)
		}()
	}
}

func TestSessionEntriesArrive(t *testing.T) {
	var s SessionEntries
	s.Reset([]string{"/a", "/b"}, 1)
	s.Arrive(3, "/d") // forward, after a reload
	if es, i := s.Entries(); !slices.Equal(es, []string{"/a", "/b", "/d", "/d"}) || i != 3 {
		t.Errorf("entries %q at %d", es, i)
	}
	if d := s.Clamp(-9); d != -3 {
		t.Errorf("Clamp(-9) = %d", d)
	}
	s.Arrive(0, "/x")
	if s.Current() != "/x" || s.Clamp(2) != 2 || s.Clamp(9) != 3 {
		t.Errorf("current %q", s.Current())
	}
}
