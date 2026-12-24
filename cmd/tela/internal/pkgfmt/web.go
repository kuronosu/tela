package pkgfmt

import (
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ZipFolder writes dir/name, a zip of the files of the folder from at its
// root, every entry with the time when, so the same files give the same
// bytes: a web app's site, or the program of its server (ADR-365). The file
// named program may be run.
func ZipFolder(dir, name, from, program string, when time.Time) (string, error) {
	var files []file
	err := filepath.WalkDir(from, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		f := file{path: filepath.ToSlash(rel), mode: 0o644, data: data}
		if f.path == program {
			f.mode = 0o755
		}
		files = append(files, f)
		return nil
	})
	if err != nil {
		return "", err
	}
	b, err := zipFiles(when, files)
	if err != nil {
		return "", err
	}
	return writeOut(dir, name, b, 0o644)
}
