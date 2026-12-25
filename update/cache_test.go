package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Check removes what earlier updates left in the cache, but the release it
// offers, what this process downloaded and what is recent.
func TestCheckCleansCache(t *testing.T) {
	f := newFixture(t, "1.0.0")
	appImage(t, "v1")
	held := f.artifact("held", "appimage", []byte("held"))
	f.publish(manifest(release("1.1.0", held)))
	old := download(t, f)

	next := f.artifact("next", "appimage", []byte("next"))
	m := manifest(release("1.2.0", next))
	m.Published = t0.Add(-30 * time.Minute)
	f.publish(m)
	dir := filepath.Dir(old.file)
	long, short := t0.Add(-staleAfter-time.Minute), t0.Add(-staleAfter+time.Minute)
	put := func(name string, at time.Time) {
		t.Helper()
		writeFiles(t, dir, map[string]string{name: "x"})
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	sum := func(c string) string { return strings.Repeat(c, 64) }
	put(held.SHA256, long)
	put(next.SHA256+".part", long)
	put(sum("a"), long)
	put(sum("b")+".part", long)
	put(sum("c")+".part", short)
	put("notes.txt", long)
	for name, at := range map[string]time.Time{stagePrefix + "1": long, stagePrefix + "2": short} {
		put(filepath.Join(name, "notes.exe"), long)
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	want := func(step string, names ...string) {
		t.Helper()
		var got []string
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			got = append(got, e.Name())
		}
		slices.Sort(names)
		if !slices.Equal(got, names) {
			t.Errorf("%s: the cache has %q, want %q", step, got, names)
		}
	}
	if u, err := Check(context.Background(), f.config()); err != nil || u.Version != "1.2.0" {
		t.Fatalf("Check: %+v, %v", u, err)
	}
	want("1.2.0 is offered", held.SHA256, next.SHA256+".part", sum("c")+".part", "notes.txt", stagePrefix+"2")
	f.setVersion("1.2.0")
	if _, err := Check(context.Background(), f.config()); !errors.Is(err, ErrUpToDate) {
		t.Fatalf("Check of the newest: %v", err)
	}
	want("nothing is offered", held.SHA256, sum("c")+".part", "notes.txt", stagePrefix+"2")
}
