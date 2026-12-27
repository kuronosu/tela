package android

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
)

// saved tells when the app has written a file, with inotify: the documents of
// SaveFile get then what it has.
type saved struct {
	mu    sync.Mutex
	f     *os.File
	files map[int32]savedFile // by the watch of its folder
}

type savedFile struct {
	name    string
	written func()
}

// follow calls written each time that a program closes the file path after
// writing it, or renames another to it, from a goroutine. The folder is only
// for this file, which need not exist.
func (s *saved) follow(path string, written func()) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.f == nil {
		fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
		if err != nil {
			return fmt.Errorf("inotify: %w", err)
		}
		s.f, s.files = os.NewFile(uintptr(fd), "inotify"), map[int32]savedFile{}
		go s.read(s.f)
	}
	c, err := s.f.SyscallConn()
	if err != nil {
		return err
	}
	var wd int
	var werr error
	if err := c.Control(func(fd uintptr) {
		wd, werr = unix.InotifyAddWatch(int(fd), filepath.Dir(path), unix.IN_CLOSE_WRITE|unix.IN_MOVED_TO)
	}); err != nil {
		return err
	}
	if werr != nil {
		return fmt.Errorf("inotify: %w", werr)
	}
	s.files[int32(wd)] = savedFile{filepath.Base(path), written}
	return nil
}

func (s *saved) read(f *os.File) {
	buf := make([]byte, 16<<10)
	for {
		n, err := f.Read(buf)
		if err != nil {
			return
		}
		for b := buf[:n]; len(b) >= unix.SizeofInotifyEvent; {
			wd := int32(binary.NativeEndian.Uint32(b))
			end := unix.SizeofInotifyEvent + int(binary.NativeEndian.Uint32(b[12:]))
			name := unix.ByteSliceToString(b[unix.SizeofInotifyEvent:end])
			b = b[end:]
			s.mu.Lock()
			file, ok := s.files[wd]
			s.mu.Unlock()
			if ok && file.name == name {
				file.written()
			}
		}
	}
}
