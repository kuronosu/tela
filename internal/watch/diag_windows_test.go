package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type basicInfo struct {
	Creation, Access, Write, Change int64
	Attributes                      uint32
	_                               uint32
}

func TestDiagnoseChangeTime(t *testing.T) {
	for _, base := range []string{t.TempDir(), `D:\a`} {
		dir, err := os.MkdirTemp(base, "ct")
		if err != nil {
			t.Log(err)
			continue
		}
		defer os.RemoveAll(dir)
		long, err := filepath.EvalSymlinks(dir)
		t.Log(dir, long, err)
		var fsname [64]uint16
		root, _ := windows.UTF16PtrFromString(filepath.VolumeName(long) + `\`)
		windows.GetVolumeInformation(root, nil, 0, nil, nil, nil, &fsname[0], 64)
		t.Log("file system", windows.UTF16ToString(fsname[:]))
		path := filepath.Join(long, "a.go")
		show := func(when string) {
			f, err := openDir(long)
			if err != nil {
				t.Log(err)
				return
			}
			buf := make([]byte, 64<<10)
			err = windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileIdBothDirectoryRestartInfo, &buf[0], uint32(len(buf)))
			f.Close()
			var info basicInfo
			g, _ := os.Open(path)
			err2 := windows.GetFileInformationByHandleEx(windows.Handle(g.Fd()), windows.FileBasicInfo, (*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)))
			g.Close()
			t.Logf("%s: listing %v (%v), after a handle %v, the file's write %d change %d (%v)", when, listChangeTimes(long), err, listChangeTimes(long), info.Write, info.Change, err2)
		}
		os.WriteFile(path, []byte("package a"), 0o644)
		fi, _ := os.Stat(path)
		show("new")
		for range 3 {
			time.Sleep(100 * time.Millisecond)
			os.WriteFile(path, []byte("package b"), 0o644)
			show("written")
			os.Chtimes(path, fi.ModTime(), fi.ModTime())
			show("put back")
			time.Sleep(300 * time.Millisecond)
			show("later")
		}
	}
}
