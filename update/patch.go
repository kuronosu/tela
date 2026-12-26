package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kuronosu/tela/internal/delta"
)

// patch returns the patch to download instead of the artifact, nil for none.
func (u *Update) patch() *Patch {
	// What is in place: a version on trial that never ran is not From.
	from := u.From
	if m := u.inst.marker; m != nil && m.Version != "" {
		from = m.Version
	}
	for i := range u.Artifact.Patches {
		p := &u.Artifact.Patches[i]
		if p.Kind != delta.Kind || !validSum(p.SHA256) || p.Size <= 0 || p.Size >= u.Artifact.Size/2 {
			continue
		}
		if u.inst.format == "appimage" {
			// The install is the old artifact itself.
			if st, err := os.Stat(u.inst.path); err != nil || verifyFile(u.inst.path, st.Size(), p.FromSHA256) != nil {
				continue
			}
		} else if p.From != from {
			continue
		}
		return p
	}
	return nil
}

// downloadPatch downloads the patch p and makes the artifact with it, at final.
func (u *Update) downloadPatch(ctx context.Context, p *Patch, final string, progress func(done, total int64)) error {
	url, err := resolveURL(u.cfg.URL, p.URL)
	if err != nil {
		return err
	}
	file := filepath.Join(filepath.Dir(final), strings.ToLower(p.SHA256))
	if err := fetchFile(ctx, u.cfg.client(), url, p.Size, p.SHA256, file, progress); err != nil {
		return err
	}
	defer os.Remove(file)
	stage, err := stageDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	made := filepath.Join(stage, "new")
	if err := u.applyPatch(ctx, file, p.Size, made, filepath.Join(stage, "old")); err != nil {
		return err
	}
	return os.Rename(made, final)
}

// applyPatch writes the artifact to the file made, from the patch in file and
// the installed files; tmp is a file for their content.
func (u *Update) applyPatch(ctx context.Context, file string, size int64, made, tmp string) error {
	pf, err := os.Open(file)
	if err != nil {
		return err
	}
	defer pf.Close()
	old, err := os.OpenFile(tmp, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer old.Close()
	f, err := os.OpenFile(made, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := &artifactWriter{ctx: ctx, f: f, sum: sha256.New(), left: u.Artifact.Size}
	err = delta.Apply(w, pf, size, contextFile{ctx, old}, func(name string) (io.ReadCloser, error) {
		if name == "" {
			return os.Open(u.inst.path)
		}
		name = filepath.FromSlash(name)
		if !filepath.IsLocal(name) {
			return nil, fmt.Errorf("the patch names a file outside the install: %q", name)
		}
		return os.Open(filepath.Join(u.inst.path, name))
	})
	if err != nil {
		return err
	}
	if w.left != 0 || !strings.EqualFold(hex.EncodeToString(w.sum.Sum(nil)), u.Artifact.SHA256) {
		return fmt.Errorf("%w: the patch makes another file", ErrHashMismatch)
	}
	return f.Close()
}

// artifactWriter writes the artifact that a patch makes, and not a byte more
// than it has.
type artifactWriter struct {
	ctx  context.Context
	f    *os.File
	sum  hash.Hash
	left int64
}

func (w *artifactWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	if w.left -= int64(len(b)); w.left < 0 {
		return 0, errors.New("the patch makes a longer file")
	}
	w.sum.Write(b)
	return w.f.Write(b)
}

// contextFile is a file whose writes end with ctx.
type contextFile struct {
	ctx context.Context
	*os.File
}

func (f contextFile) Write(b []byte) (int, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}
	return f.File.Write(b)
}
