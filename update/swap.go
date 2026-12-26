package update

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// swap is a change of the entries of a zip folder: those of In come from the
// folder From of .update, those of Out go to the folder Aside. It is in the
// state from before the first rename until after the last one, so that what a
// killed process left is finished or undone, by the next start of the program
// or the next Apply (recoverSwap).
//
// The programs are the last entries to change, and one takes the place of
// another in a single step (replace), so there is always one in the folder, which
// can be started and do it. The last of In is the new version's program: the swap
// is done once it is in, and undone before that; only programs of other names are
// taken out after it.
type swap struct {
	From  string   `json:"from"`
	Aside string   `json:"aside"`
	Out   []string `json:"out"`
	In    []string `json:"in"`
	// Programs are the entries of Out and In that go last.
	Programs []string `json:"programs"`

	// What the state has once done: the version put in place, or the one
	// taken out.
	Pending  *pending  `json:"pending,omitempty"`
	Rollback *Rollback `json:"rollback,omitempty"`
}

// newSwap returns the swap that brings the entries news from the folder from,
// and takes out those of out and those that news would overwrite. exe is the new
// version's program, and programs the others that a user may start.
func (in *install) newSwap(from, aside string, out, news []string, exe string, programs ...string) *swap {
	s := &swap{From: from, Aside: aside, In: slices.Clone(news), Programs: append(programs, exe)}
	for _, n := range slices.Concat(out, news) {
		if validEntry(n) && n != ".update" && !slices.Contains(s.Out, n) && exists(filepath.Join(in.path, n)) {
			s.Out = append(s.Out, n)
		}
	}
	last := func(n string) int {
		switch {
		case strings.EqualFold(n, exe):
			return 2
		case s.program(n):
			return 1
		}
		return 0
	}
	for _, names := range [][]string{s.Out, s.In} {
		slices.SortStableFunc(names, func(a, b string) int { return last(a) - last(b) })
	}
	return s
}

func (s *swap) program(n string) bool {
	return slices.ContainsFunc(s.Programs, func(p string) bool { return strings.EqualFold(n, p) })
}

// valid reports whether the names, read from a file, are such as newSwap gives.
func (s *swap) valid() bool {
	bad := func(n string) bool { return !validEntry(n) || n == ".update" }
	return len(s.In) > 0 && (s.From == "new" || s.From == "old") && (s.Aside == "old" || s.Aside == "failed") && s.From != s.Aside &&
		!slices.ContainsFunc(s.Out, bad) && !slices.ContainsFunc(s.In, bad)
}

// Replaced in tests: the steps of a swap.
var (
	rename = os.Rename
	link   = os.Link
	// renameOver renames src, below the folder dir, over dir's entry n. On
	// Windows it does so also when n is a program that runs, if that has
	// another link: os.Root asks for POSIX semantics there.
	renameOver = func(dir, src, n string) error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		if src, err = filepath.Rel(dir, src); err != nil {
			return err
		}
		return root.Rename(src, n)
	}
)

// replace puts the file src in place of the entry n of dir, which goes to aside,
// in one step: a hard link keeps it. Where that cannot be, as on a FAT volume, it
// takes two renames, with a moment between them without n.
func replace(dir, src, n, aside string) error {
	dst := filepath.Join(dir, n)
	if link(dst, aside) == nil {
		if renameOver(dir, src, n) == nil {
			return nil
		}
		drop(aside)
	}
	if err := rename(dst, aside); err != nil {
		return err
	}
	return rename(src, dst)
}

// drop removes the link p of a file that has another one. A system that does not
// put a file over a program that runs may not delete a link of it either, and
// then it gets another name, for the next Apply to delete.
func drop(p string) {
	if os.Remove(p) != nil {
		os.Rename(p, p+".link")
	}
}

// sameFile reports whether a and b are links of one file.
func sameFile(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// do makes the change.
func (s *swap) do(in *install) error {
	from, aside := filepath.Join(in.updateDir(), s.From), filepath.Join(in.updateDir(), s.Aside)
	if err := os.MkdirAll(aside, 0o755); err != nil {
		return err
	}
	// An entry that is missing was listed twice, in other cases on Windows.
	for _, n := range s.Out {
		if !s.program(n) && exists(filepath.Join(in.path, n)) {
			if err := rename(filepath.Join(in.path, n), filepath.Join(aside, n)); err != nil {
				return err
			}
		}
	}
	for _, n := range s.In {
		if !exists(filepath.Join(from, n)) {
			continue
		}
		var err error
		if s.program(n) && exists(filepath.Join(in.path, n)) {
			err = replace(in.path, filepath.Join(from, n), n, filepath.Join(aside, n))
		} else {
			err = rename(filepath.Join(from, n), filepath.Join(in.path, n))
		}
		if err != nil {
			return err
		}
	}
	return s.takeOut(in)
}

// takeOut moves the programs that nothing replaced out of the folder, the last
// part of do.
func (s *swap) takeOut(in *install) error {
	for _, n := range s.Out {
		if s.gone(n) && exists(filepath.Join(in.path, n)) {
			if err := rename(filepath.Join(in.path, n), filepath.Join(in.updateDir(), s.Aside, n)); err != nil {
				return err
			}
		}
	}
	return nil
}

// gone reports whether n is a program that In does not replace.
func (s *swap) gone(n string) bool {
	return s.program(n) && !slices.ContainsFunc(s.In, func(i string) bool { return strings.EqualFold(n, i) })
}

// undo puts the folder back as it was, from wherever do, or another undo,
// stopped.
func (s *swap) undo(in *install) error {
	from, aside := filepath.Join(in.updateDir(), s.From), filepath.Join(in.updateDir(), s.Aside)
	// back brings the entries of Out for which which holds, and that are missing.
	back := func(which func(n string) bool) error {
		for _, n := range slices.Backward(s.Out) {
			if which(n) && !exists(filepath.Join(in.path, n)) && exists(filepath.Join(aside, n)) {
				if err := rename(filepath.Join(aside, n), filepath.Join(in.path, n)); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := back(s.program); err != nil {
		return err
	}
	for _, n := range slices.Backward(s.In) {
		path, next, kept := filepath.Join(in.path, n), filepath.Join(from, n), filepath.Join(aside, n)
		if !exists(path) {
			continue
		}
		var err error
		switch {
		case s.program(n) && slices.Contains(s.Out, n):
			if sameFile(path, kept) {
				drop(kept) // do was between the steps of replace
			} else if exists(kept) { // else it never went out, or is back
				if sameFile(path, next) {
					drop(next) // and here an undo was
				}
				err = replace(in.path, kept, n, next)
			}
		case exists(next):
		case slices.Contains(s.Out, n) && !exists(kept): // the installed one never went out, or is back
		default:
			err = rename(path, next)
		}
		if err != nil {
			return err
		}
	}
	return back(func(n string) bool { return !s.program(n) })
}

// done reports whether the new version's program is in.
func (s *swap) done(in *install) bool {
	n := s.In[len(s.In)-1]
	return !exists(filepath.Join(in.updateDir(), s.From, n)) && exists(filepath.Join(in.path, n)) &&
		(!slices.Contains(s.Out, n) || exists(filepath.Join(in.updateDir(), s.Aside, n)))
}

// runSwap makes the swap s and saves the state it leaves. When a rename fails
// (on Windows, for a file that another process holds open) the folder is put
// back as it was; when that fails too, the error is an *interruptedSwap and s
// stays in the state.
func (in *install) runSwap(st *installState, s *swap) error {
	st.Swap = s
	if err := in.saveState(st); err != nil {
		st.Swap = nil
		return err
	}
	if err := s.do(in); err != nil {
		if uerr := in.undoSwap(st); uerr != nil {
			return &interruptedSwap{err: err, undo: uerr, aside: filepath.Join(in.updateDir(), s.Aside)}
		}
		return err
	}
	return in.finishSwap(st)
}

// recoverSwap finishes or undoes the swap that a process left in st. Call it
// with the lock of lockSwap held since before st was read.
func (in *install) recoverSwap(st *installState) error {
	switch s := st.Swap; {
	case s == nil:
		return nil
	case !s.valid():
		st.Swap = nil // not one that Tela wrote
		return nil
	case s.done(in):
		if err := s.takeOut(in); err != nil {
			return fmt.Errorf("update: finishing an update: %w", err)
		}
		return in.finishSwap(st)
	}
	if err := in.undoSwap(st); err != nil {
		return fmt.Errorf("update: putting back the files of an update that did not finish: %w", err)
	}
	return nil
}

func (in *install) undoSwap(st *installState) error {
	if err := st.Swap.undo(in); err != nil {
		return err
	}
	return in.endSwap(st)
}

func (in *install) finishSwap(st *installState) error {
	s := st.Swap
	st.Pending = s.Pending
	if s.Rollback != nil {
		st.Rollbacks = append(st.Rollbacks, *s.Rollback)
	}
	return in.endSwap(st)
}

// endSwap takes the swap out of the state, and then removes what is left in its
// folders. The old copy stays.
func (in *install) endSwap(st *installState) error {
	s := st.Swap
	st.Swap = nil
	if err := in.saveState(st); err != nil {
		st.Swap = s
		return err
	}
	for _, d := range []string{s.From, s.Aside} {
		if d != "old" {
			// On Windows a program that runs stays, until the next swap.
			os.RemoveAll(filepath.Join(in.updateDir(), d))
		}
	}
	return nil
}

// interruptedSwap is the error of a swap that could neither be finished nor
// undone.
type interruptedSwap struct {
	err, undo error
	aside     string // the folder of the entries set aside
}

func (e *interruptedSwap) Error() string {
	return fmt.Sprintf("update: %v; putting the folder back failed too (%v): the entries set aside are in %s, and the next start of the app or the next Apply puts them back", e.err, e.undo, e.aside)
}

func (e *interruptedSwap) Unwrap() error { return e.err }

// errSwapping is the error of a second process that would change the folder.
var errSwapping = errors.New("update: another process of the app is changing the installed files")

// lockSwap takes the lock of the folder's swaps, which the system releases when
// the process ends: a state with a swap and no lock is what a killed one left.
// It does not wait: errSwapping when another process has it.
func (in *install) lockSwap() (unlock func(), err error) {
	if err := os.MkdirAll(in.updateDir(), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(in.updateDir(), "lock"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// recoverAtStart recovers the swap that a killed process left in the folder of
// the running program, which may have no marker now.
func recoverAtStart() error {
	exe, err := detectEnv().executable()
	if err != nil {
		return nil
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	in := &install{format: "zip", path: filepath.Dir(exe), exe: exe}
	if !exists(in.statePath()) {
		return nil
	}
	stateMu.Lock()
	defer stateMu.Unlock()
	if st, err := in.loadState(); err != nil || st.Swap == nil {
		return nil // startCheck goes on
	}
	unlock, err := in.lockSwap()
	if err != nil {
		if errors.Is(err, errSwapping) {
			return nil // it runs, and is at it
		}
		return err
	}
	defer unlock()
	st, err := in.loadState()
	if err != nil {
		return err
	}
	return in.recoverSwap(st)
}

// applyFolder moves the entries of the zip in file into the folder.
func applyFolder(in *install, st *installState, file, stage string, replacing bool, p *pending) error {
	if err := extractZip(file, stage); err != nil {
		return err
	}
	root, m, err := zipRoot(stage)
	if err != nil {
		return err
	}
	news := m.Files
	if len(news) == 0 {
		ents, err := os.ReadDir(root)
		if err != nil {
			return err
		}
		for _, e := range ents {
			news = append(news, e.Name())
		}
	}
	for _, n := range news {
		if !validEntry(n) || n == ".update" {
			return fmt.Errorf("update: the new %s lists %q, which is not a top-level name it may hold", MarkerName, n)
		}
		if _, err := os.Lstat(filepath.Join(root, n)); err != nil {
			return fmt.Errorf("update: the new %s lists %q, which the artifact lacks", MarkerName, n)
		}
	}
	dir := in.updateDir()
	next, old := filepath.Join(dir, "new"), filepath.Join(dir, "old")
	os.RemoveAll(next)
	if err := moveTo(root, next); err != nil {
		return err
	}
	programs := []string{filepath.Base(in.exe)}
	if cur, err := readMarker(filepath.Join(in.path, MarkerName)); err == nil {
		programs = append(programs, cur.Exe)
	}
	p.Files = news
	var s *swap
	if replacing {
		// The installed entries are the version on trial, which never ran:
		// they are deleted once the new version is in, and the old copy
		// stays.
		os.RemoveAll(filepath.Join(dir, "failed"))
		s = in.newSwap("new", "failed", st.Pending.Files, news, m.Exe, programs...)
	} else {
		// The old copy is the installed entries: the old marker's and any
		// the new version would overwrite. From here on there is no other,
		// so the state may not have a version on trial.
		if err := in.saveState(st); err != nil {
			return err
		}
		if err := os.RemoveAll(old); err != nil {
			return fmt.Errorf("update: cannot remove the previous old copy (%w); restart the app before applying another update", err)
		}
		s = in.newSwap("new", "old", in.marker.Files, news, m.Exe, programs...)
		p.OldFiles = s.Out
	}
	s.Pending = p
	if err := in.runSwap(st, s); err != nil {
		return err
	}
	in.exe = filepath.Join(in.path, m.Exe)
	return nil
}

// rollbackFolder puts the old copy of the folder back.
func rollbackFolder(in *install, st *installState, r Rollback) error {
	old := filepath.Join(in.updateDir(), "old")
	olds := slices.DeleteFunc(slices.Clone(st.Pending.OldFiles), func(n string) bool {
		return !validEntry(n) || !exists(filepath.Join(old, n))
	})
	exe := filepath.Base(in.exe)
	programs := []string{exe}
	if m, err := readMarker(filepath.Join(old, MarkerName)); err == nil {
		exe = m.Exe
	}
	if !slices.ContainsFunc(olds, func(n string) bool { return strings.EqualFold(n, exe) }) {
		return fmt.Errorf("the old copy in %s has no %s: %w", old, exe, fs.ErrNotExist)
	}
	// The running program is the new version's: renamed aside, it is deleted
	// by the next swap.
	os.RemoveAll(filepath.Join(in.updateDir(), "failed"))
	s := in.newSwap("old", "failed", st.Pending.Files, olds, exe, programs...)
	s.Rollback = &r
	return in.runSwap(st, s)
}
