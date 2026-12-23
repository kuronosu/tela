//go:build !js

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sync"

	"github.com/kuronosu/tela/web"
)

// store keeps the boards that nobody has open: a file for each in a folder, or
// all of them in memory when it has none.
type store struct {
	dir string // "" keeps them in memory
	err error  // why the folder cannot be used; every call returns it

	mu     sync.Mutex
	memory map[string][]byte
	count  int // of boards
}

// saved is a board in its file.
type saved struct {
	Version int
	Title   string
	Items   []*Item
	// Sessions are who changed it lately, for a client that comes back after
	// the server started again.
	Sessions []session
}

// session is a client's secret (Visit.Session) and the number of its last
// change that the board has.
type session struct {
	Key  string
	Last int
}

const savedVersion = 1

// maxBoards is how many boards a store takes. Nothing deletes one: whoever runs
// the server does, as files.
const maxBoards = 5000

var (
	errNoBoard = web.Errorf(web.NotFound, "There is no such board. Check that the link is whole.")
	errDamaged = web.Errorf(web.Internal, "This board cannot be read. Its file was left as it is.")
)

// boardID is what rand.Text makes, 130 random bits. An ID goes into the name of
// a file, so nothing else gets that far.
var boardID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func openStore(dir string) *store {
	s := &store{dir: dir, memory: map[string][]byte{}}
	if dir == "" {
		return s
	}
	if s.err = os.MkdirAll(dir, 0o700); s.err != nil {
		return s
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	s.count, s.err = len(files), err
	return s
}

func (s *store) file(id string) string { return filepath.Join(s.dir, id+".json") }

// load reads a board. One that cannot be read is an error for whoever asks for
// it, and stays as it is for someone to look at.
func (s *store) load(id string) (saved, error) {
	if s.err != nil {
		return saved{}, s.err
	}
	if !boardID.MatchString(id) {
		return saved{}, errNoBoard
	}
	var data []byte
	if s.dir == "" {
		s.mu.Lock()
		data = s.memory[id]
		s.mu.Unlock()
		if data == nil {
			return saved{}, errNoBoard
		}
	} else {
		var err error
		if data, err = os.ReadFile(s.file(id)); errors.Is(err, fs.ErrNotExist) {
			return saved{}, errNoBoard
		} else if err != nil {
			return saved{}, err
		}
	}
	var b saved
	if err := json.Unmarshal(data, &b); err != nil {
		return saved{}, fmt.Errorf("%w (%s: %w)", errDamaged, s.file(id), err)
	}
	if b.Version != savedVersion {
		return saved{}, fmt.Errorf("%w (%s: it has the version %d)", errDamaged, s.file(id), b.Version)
	}
	for _, it := range b.Items {
		if it == nil || !validID(it.ID) {
			return saved{}, fmt.Errorf("%w (%s: an item has no ID)", errDamaged, s.file(id))
		}
	}
	return b, nil
}

// add saves a new board.
func (s *store) add(id string, b saved) error {
	s.mu.Lock()
	full := s.count >= maxBoards
	if !full {
		s.count++
	}
	s.mu.Unlock()
	if full {
		return web.Errorf(web.Unavailable, "This server has no room for another board.")
	}
	err := s.save(id, b)
	if err != nil {
		s.mu.Lock()
		s.count--
		s.mu.Unlock()
	}
	return err
}

// save writes the whole file and then gives it its name, so that a crash
// leaves the old one.
func (s *store) save(id string, b saved) error {
	if s.err != nil {
		return s.err
	}
	b.Version = savedVersion
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if s.dir == "" {
		s.mu.Lock()
		s.memory[id] = data
		s.mu.Unlock()
		return nil
	}
	f, err := os.CreateTemp(s.dir, "board-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already when all went well
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync() // or the name could get there before the content
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), s.file(id))
}
