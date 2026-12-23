//go:build !js

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/kuronosu/tela/web"
)

// files are the names in a folder.
func files(t *testing.T, dir string) []string {
	t.Helper()
	list, err := os.ReadDir(dir)
	must(t, err)
	var names []string
	for _, f := range list {
		names = append(names, f.Name())
	}
	return names
}

// A board is saved when the last person leaves, is let go from memory, and is
// there the next time.
func TestSaved(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "boards")
	h := freshBoards(t, dir)
	id := newBoard(t, h, sample()...)
	r, err := h.open(id)
	must(t, err)
	ana := enter(t, r, "Ana")
	must(t, second(r.post(Update{Token: ana.token, Changes: change(1,
		add(note("new", "Kept")), Op{Do: Rename, Item: Item{Text: "Roof"}}, remove("sample-1"))})))
	want := contents(r.doc)
	h.close(r)
	if len(h.rooms) != 0 {
		t.Error("nobody is there, and the board is in memory")
	}
	if got := files(t, dir); !reflect.DeepEqual(got, []string{id + ".json"}) {
		t.Errorf("the folder has %q", got)
	}
	r = openRoom(t, freshBoards(t, dir), id)
	if got := contents(r.doc); r.doc.Title != "Roof" || !reflect.DeepEqual(got, want) {
		t.Errorf("read again: %q, %d items and not %d", r.doc.Title, len(got), len(want))
	}
}

// A change is not a write: many go in one, which the end of the program does
// not wait for either.
func TestFlush(t *testing.T) {
	dir := t.TempDir()
	h := freshBoards(t, dir)
	id := newBoard(t, h)
	r := openRoom(t, h, id)
	ana := enter(t, r, "Ana")
	must(t, second(r.post(Update{Token: ana.token, Changes: change(1, add(note("a", "Kept")))})))
	r.mu.Lock()
	if !r.dirty || !r.timer {
		t.Error("the change is not going to be saved")
	}
	r.mu.Unlock()
	h.flush()
	if b, err := h.store.load(id); err != nil || len(b.Items) != 1 {
		t.Errorf("after the end: %+v, %v", b, err)
	}
}

// A file that cannot be read is an error for its board alone, and nobody
// writes over it.
func TestDamagedFile(t *testing.T) {
	dir := t.TempDir()
	h := freshBoards(t, dir)
	good := newBoard(t, h)
	for _, content := range []string{"", "not json", `{"Version":1,"Items":[null]}`, `{"Version":99}`, `{"Version":1,"Items":[{"id":"a","x":`} {
		id := newBoard(t, h)
		path := h.store.file(id)
		must(t, os.WriteFile(path, []byte(content), 0o600))
		_, err := h.open(id)
		if e, ok := errors.AsType[*web.Error](err); !ok || e.Code != web.Internal || strings.Contains(e.Message, dir) {
			t.Errorf("%q: %v", content, err)
		}
		h.flush()
		if data, _ := os.ReadFile(path); string(data) != content {
			t.Errorf("%q was written over with %q", content, data)
		}
		// Someone mended it.
		must(t, h.store.save(id, saved{Title: "Mended"}))
		if r, err := h.open(id); err != nil || r.doc.Title != "Mended" {
			t.Errorf("mended: %v", err)
		} else {
			h.close(r)
		}
	}
	openRoom(t, h, good)
}

// A board that cannot be saved stays in memory, and the old file as it was.
func TestCannotSave(t *testing.T) {
	dir := t.TempDir()
	h := freshBoards(t, dir)
	id := newBoard(t, h)
	r, err := h.open(id)
	must(t, err)
	ana := enter(t, r, "Ana")
	must(t, second(r.post(Update{Token: ana.token, Changes: change(1, add(note("a", "")))})))
	h.store.dir = filepath.Join(dir, "gone")
	h.close(r)
	if h.rooms[id] != r || !r.dirty {
		t.Fatal("what was not saved is gone")
	}
	h.store.dir = dir
	if again := openRoom(t, h, id); again != r {
		t.Error("another copy of the board is open")
	}
	h.flush()
	if b, err := h.store.load(id); err != nil || len(b.Items) != 1 {
		t.Errorf("saved at last: %+v, %v", b, err)
	}
}

// Only what this server makes is an ID, and no other gets near a path.
func TestBoardIDs(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "secret.json"), []byte(`{"Version":1,"Title":"Secret"}`), 0o600))
	h := freshBoards(t, filepath.Join(dir, "boards"))
	id := newBoard(t, h)
	for _, bad := range []string{"", ".", "../secret", "..%2Fsecret", id + "/", strings.ToLower(id), id[1:], id + "A", id + "\n", strings.Repeat("A", 25) + "\x00", newBoardID} {
		if _, err := h.open(bad); !errors.Is(err, web.NotFound) {
			t.Errorf("open(%q): %v", bad, err)
		}
		if _, err := h.store.load(bad); !errors.Is(err, web.NotFound) {
			t.Errorf("load(%q): %v", bad, err)
		}
	}
	if len(h.rooms) != 0 {
		t.Errorf("%d rooms for boards that are not", len(h.rooms))
	}
	if _, err := os.Stat(h.store.file(newBoardID)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("asking for a board made it")
	}
}

// newBoardID is a good ID, of no board.
const newBoardID = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

// With a folder that cannot be, every call says so.
func TestNoFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	must(t, os.WriteFile(file, nil, 0o600))
	s := openStore(filepath.Join(file, "boards"))
	if _, err := s.load(newBoardID); err == nil || errors.Is(err, web.NotFound) {
		t.Errorf("load: %v", err)
	}
	if err := s.add(newBoardID, saved{}); err == nil {
		t.Error("add did not fail")
	}
}
