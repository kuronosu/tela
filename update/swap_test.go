package update

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// killed is the panic that stands for the end of the process in the middle of
// a swap.
type killed struct{}

// killAfter runs do, ending it before the rename number n (from 0) of a swap,
// and reports whether that ended it.
func killAfter(t *testing.T, n int, do func()) (dead bool) {
	t.Helper()
	old := rename
	defer func() {
		rename = old
		if r := recover(); r != nil {
			if _, ok := r.(killed); !ok {
				panic(r)
			}
			dead = true
		}
	}()
	rename = func(src, dst string) error {
		if n == 0 {
			panic(killed{})
		}
		n--
		return os.Rename(src, dst)
	}
	do()
	return false
}

// folder returns the files of dir, but .update's, with their contents.
func folder(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".update" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			fmt.Fprintf(&b, "%s: %s\n", d.Name(), readFile(t, p))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// TestSwapKilled ends an Apply, one that replaces a version that never ran and
// a rollback at every rename. The program that is in the folder then puts it
// back as it was, or finishes, at its next start, also when that is ended as
// well; and the update goes on from there. Between the renames of the program
// itself there is none, which is the one moment without a way back.
func TestSwapKilled(t *testing.T) {
	apply := func(f *fixture, v string, ago time.Duration) {
		f.t.Helper()
		m := manifest(zipRelease(f, v))
		m.Published = t0.Add(-ago)
		f.publish(m)
		if err := download(f.t, f).Apply(); err != nil {
			f.t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		// prepare leaves the folder as the swap finds it, and swap makes it.
		prepare, swap func(f *fixture)
		// versions are those of the program before and after it.
		versions [2]string
		// rolledBack is the number of rollbacks after it.
		rolledBack int
		// last is what the folder has once the version is rolled back: the
		// one that applied it, which after a recovery is the one that is in.
		last string
	}{
		{"apply", func(*fixture) {}, func(f *fixture) { apply(f, "1.1.0", 40*time.Minute) }, [2]string{"1.0.0", "1.1.0"}, 0, "old.dll: old\n"},
		{"replace", func(f *fixture) { apply(f, "1.1.0", 40*time.Minute) }, func(f *fixture) { apply(f, "1.2.0", 30*time.Minute) }, [2]string{"1.1.0", "1.2.0"}, 0, "new.dll: new 1.1.0\n"},
		{"rollback", func(f *fixture) {
			apply(f, "1.1.0", 40*time.Minute)
			f.setVersion("1.1.0")
			if got := starts(f.t, HealthyStarts); got != "" {
				f.t.Fatalf("a start of the trial starts %q", got)
			}
		}, func(f *fixture) { startCheck() }, [2]string{"1.1.0", "1.0.0"}, 1, "old.dll: old\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// again is the rename at which the recovery is ended too.
			for again := range 4 {
				without := 0
				for n := 0; ; n++ {
					f := newFixture(t, "1.0.0")
					dir, exe := zipInstall(t)
					tc.prepare(f)
					before := folder(t, dir)
					if !killAfter(t, n, func() { tc.swap(f) }) {
						if n < 5 {
							t.Errorf("the swap took %d renames", n)
						}
						break
					}
					step := fmt.Sprintf("ended at rename %d, then at %d", n, again)
					if !exists(exe) {
						without++
						continue
					}
					running := func() string {
						v := strings.TrimPrefix(readFile(t, exe), "v")
						if v == "1.0" {
							v = "1.0.0" // zipInstall's
						}
						f.setVersion(v)
						return v
					}
					if v := running(); v != tc.versions[0] {
						t.Fatalf("%s: %s is in the folder", step, v)
					}
					killAfter(t, again, func() {
						if err := recoverAtStart(); err != nil {
							t.Errorf("%s: %v", step, err)
						}
					})
					if !exists(exe) {
						t.Fatalf("%s: the recovery took the program out", step)
					}
					running()
					if err := recoverAtStart(); err != nil {
						t.Fatalf("%s: %v", step, err)
					}
					if got := folder(t, dir); got != before {
						t.Fatalf("%s: the folder is\n%s\nwant\n%s", step, got, before)
					}
					if exists(filepath.Join(dir, ".update", "new")) {
						t.Errorf("%s: the new files are still there", step)
					}
					// The same swap, whole.
					tc.swap(f)
					if v := running(); v != tc.versions[1] {
						t.Fatalf("%s: then the swap left %s", step, v)
					}
					st, err := (&install{format: "zip", path: dir}).loadState()
					if err != nil || st.Swap != nil || len(st.Rollbacks) != tc.rolledBack || (st.Pending == nil) != (tc.rolledBack > 0) {
						t.Errorf("%s: the state is %+v, %v", step, st, err)
					}
					if tc.rolledBack == 0 {
						if got := starts(t, HealthyStarts+1); got != exe {
							t.Errorf("%s: the rollback starts %q", step, got)
						}
					}
					if got := folder(t, dir); !strings.Contains(got, tc.last) || strings.Count(got, ".dll") != 2 {
						t.Errorf("%s: after the rollback the folder is\n%s", step, folder(t, dir))
					}
				}
				if without != 1 {
					t.Errorf("%d moments without a program, want 1", without)
				}
			}
		})
	}
}

// A process that ends after the last rename and before it says so in the state
// left a whole swap: the next start takes it as one.
func TestSwapKilledAtTheEnd(t *testing.T) {
	f := newFixture(t, "1.0.0")
	dir, exe := zipInstall(t)
	in := &install{format: "zip", path: dir}
	f.publish(manifest(zipRelease(f, "1.1.0")))
	u := download(t, f)
	var journal []byte
	setVar(t, &rename, func(src, dst string) error {
		journal = []byte(readFile(t, in.statePath()))
		return os.Rename(src, dst)
	})
	if err := u.Apply(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in.statePath(), journal, 0o600); err != nil {
		t.Fatal(err)
	}
	f.setVersion("1.1.0")
	if err := recoverAtStart(); err != nil {
		t.Fatal(err)
	}
	if st, err := in.loadState(); err != nil || st.Swap != nil || st.Pending == nil || st.Pending.Version != "1.1.0" {
		t.Errorf("the state: %+v, %v", st, err)
	}
	if got := starts(t, HealthyStarts+1); got != exe || readFile(t, exe) != "v1.0" {
		t.Errorf("the rollback starts %q, which is %q", got, readFile(t, exe))
	}
}

// While a process changes the folder, another one leaves it alone.
func TestSwapLocked(t *testing.T) {
	f := newFixture(t, "1.0.0")
	dir, exe := zipInstall(t)
	in := &install{format: "zip", path: dir}
	f.publish(manifest(zipRelease(f, "1.1.0")))
	u := download(t, f)
	killAfter(t, 2, func() { u.Apply() })
	mid := folder(t, dir)
	unlock, err := in.lockSwap() // as another process: locks are the open file's
	if err != nil {
		t.Fatal(err)
	}
	if err := recoverAtStart(); err != nil {
		t.Error(err)
	}
	if err := u.Apply(); err != errSwapping {
		t.Errorf("Apply = %v, want %v", err, errSwapping)
	}
	if got := folder(t, dir); got != mid {
		t.Errorf("the folder was changed:\n%s", got)
	}
	unlock()
	if err := u.Apply(); err != nil || readFile(t, exe) != "v1.1.0" {
		t.Errorf("Apply after it: %v, %s", err, readFile(t, exe))
	}
}

// A rollback without an old copy leaves the folder as it is.
func TestRollbackWithoutOldCopy(t *testing.T) {
	f := newFixture(t, "1.0.0")
	dir, exe := zipInstall(t)
	f.publish(manifest(zipRelease(f, "1.1.0")))
	if err := download(t, f).Apply(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(dir, ".update", "old")); err != nil {
		t.Fatal(err)
	}
	f.setVersion("1.1.0")
	if got := starts(t, HealthyStarts+2); got != "" || readFile(t, exe) != "v1.1.0" {
		t.Errorf("it starts %q; the program is %q", got, readFile(t, exe))
	}
}
