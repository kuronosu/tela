package watch

import (
	"encoding/binary"
	"io/fs"
	"path/filepath"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// changeTime returns 0: a FileInfo of package os leaves the change time out
// on Windows. The listings of a walk have it.
func changeTime(fs.FileInfo) int64 { return 0 }

// listings gives the change times of the files of one walk. NTFS keeps one
// for each file, which moves with every write and which the programs that
// put a modification time back leave alone, and lists it with the names:
// reading a directory's listing once more costs no handle per file.
type listings struct{ dirs map[string]map[string]int64 }

// changeTime returns the change time of the file at path, 0 when its
// directory does not tell (some file systems).
func (l *listings) changeTime(path string, _ fs.FileInfo) int64 {
	dir, name := filepath.Split(path)
	times, ok := l.dirs[dir]
	if !ok {
		times = listChangeTimes(filepath.Clean(dir))
		if l.dirs == nil {
			l.dirs = map[string]map[string]int64{}
		}
		l.dirs[dir] = times
	}
	return times[name]
}

// The offsets in FILE_ID_BOTH_DIR_INFO.
const (
	dirNextEntry  = 0
	dirChangeTime = 32
	dirNameLength = 60
	dirName       = 104
)

// listChangeTimes returns the change time of each name in dir, as much as
// could be read.
func listChangeTimes(dir string) map[string]int64 {
	f, err := openDir(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	times := map[string]int64{}
	// Windows refuses a buffer that does not begin at a multiple of 8, as one
	// of bytes may.
	words := make([]uint64, 8<<10)
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&words[0])), 8*len(words))
	class := uint32(windows.FileIdBothDirectoryRestartInfo)
	var name []uint16
	for {
		if err := windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), class, &buf[0], uint32(len(buf))); err != nil {
			return times // ERROR_NO_MORE_FILES at the end
		}
		class = windows.FileIdBothDirectoryInfo
		for at := 0; ; {
			e := buf[at:]
			n := int(binary.LittleEndian.Uint32(e[dirNameLength:]))
			name = name[:0]
			for i := 0; i < n; i += 2 {
				name = append(name, binary.LittleEndian.Uint16(e[dirName+i:]))
			}
			times[string(utf16.Decode(name))] = int64(binary.LittleEndian.Uint64(e[dirChangeTime:]))
			next := int(binary.LittleEndian.Uint32(e[dirNextEntry:]))
			if next == 0 {
				break
			}
			at += next
		}
	}
}
