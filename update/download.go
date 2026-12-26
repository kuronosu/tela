package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Download fetches the update's artifact into the app's cache folder
// (desktop.CacheDir, under update/) and checks its size and SHA-256
// against the manifest's: a file that differs is deleted
// ([ErrHashMismatch]). progress, when not nil, is called on Download's
// goroutine as bytes arrive, with the bytes done and the total.
//
// When the manifest has a patch for the installed version that is less than
// half the artifact, Download fetches the patch and makes the artifact from it
// and the installed files, in a few seconds more; the total is then the
// patch's. The result has the artifact's SHA-256 or it is not used: Download
// then fetches the whole artifact, as it does when anything else fails, and
// progress starts again with its total.
//
// An interrupted download resumes where it stopped on the next call when
// the server supports range requests, and a file already downloaded is
// not fetched again. Cancel it with ctx. A [Check] removes the downloads of
// other releases that were not applied, once they are a day old.
func (u *Update) Download(ctx context.Context, progress func(done, total int64)) error {
	if !validSum(u.Artifact.SHA256) || u.Artifact.Size < 0 {
		return fmt.Errorf("update: the manifest's artifact has no valid sha256 and size")
	}
	dir, err := cacheDir()
	if err != nil {
		return err
	}
	final := filepath.Join(dir, strings.ToLower(u.Artifact.SHA256))
	total := u.Artifact.Size
	if verifyFile(final, total, u.Artifact.SHA256) == nil {
		u.ready(final)
		if progress != nil {
			progress(total, total)
		}
		return nil
	}
	// A whole download that began goes on.
	if st, err := os.Stat(final + ".part"); err != nil || st.Size() == 0 {
		if p := u.patch(); p != nil {
			if err := u.downloadPatch(ctx, p, final, progress); err == nil {
				u.ready(final)
				return nil
			} else if ctx.Err() != nil {
				return err
			}
		}
	}
	if err := fetchFile(ctx, u.cfg.client(), u.url, total, u.Artifact.SHA256, final, progress); err != nil {
		return err
	}
	u.ready(final)
	return nil
}

// fetchFile downloads url to the file final, by way of final.part, which a
// later call goes on with. The file has the size total and the SHA-256 sum.
func fetchFile(ctx context.Context, c *http.Client, url string, total int64, sum, final string, progress func(done, total int64)) error {
	part := final + ".part"
	h := sha256.New()
	var done int64
	f, err := os.OpenFile(part, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	// Resume: hash what is there. A part with every byte is a download
	// that ended between its last write and the rename.
	n, err := io.Copy(h, f)
	switch {
	case err == nil && n == total && strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sum):
		if err := f.Close(); err != nil {
			return err
		}
		if err := os.Rename(part, final); err != nil {
			return err
		}
		if progress != nil {
			progress(total, total)
		}
		return nil
	case err == nil && n > 0 && n < total:
		done = n
	default:
		h.Reset()
		if err := f.Truncate(0); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	if done > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(done, 10)+"-")
	}
	res, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("update: %w", err)
	}
	defer res.Body.Close()
	switch {
	case done > 0 && res.StatusCode == http.StatusPartialContent && strings.HasPrefix(res.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(done, 10)+"-"):
	case res.StatusCode == http.StatusOK:
		if done > 0 { // the server ignored the range: start over
			done = 0
			h.Reset()
			if err := f.Truncate(0); err != nil {
				return err
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("update: GET %s: %s", url, res.Status)
	}
	if progress != nil {
		progress(done, total)
	}
	w := &progressWriter{w: io.MultiWriter(f, h), done: done, total: total, progress: progress}
	_, err = io.Copy(w, io.LimitReader(res.Body, total-done+1))
	if err != nil {
		return fmt.Errorf("update: download: %w", err) // keep the part for a resume
	}
	if w.done > total {
		f.Close() // Windows deletes no open file
		os.Remove(part)
		return fmt.Errorf("%w: the file is larger than %d bytes", ErrHashMismatch, total)
	}
	if w.done < total {
		return fmt.Errorf("update: download: %w after %d of %d bytes", io.ErrUnexpectedEOF, w.done, total)
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, sum) {
		f.Close() // Windows deletes no open file
		os.Remove(part)
		return fmt.Errorf("%w: SHA-256 %s, want %s", ErrHashMismatch, got, sum)
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(part, final)
}

type progressWriter struct {
	w           io.Writer
	done, total int64
	progress    func(done, total int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	p.done += int64(n)
	if p.progress != nil && n > 0 {
		p.progress(min(p.done, p.total), p.total)
	}
	return n, err
}

// validSum reports whether sum is a SHA-256 in hex, which names files too.
func validSum(sum string) bool {
	b, err := hex.DecodeString(sum)
	return err == nil && len(b) == sha256.Size
}

// verifyFile checks the size and SHA-256 of the file at path.
func verifyFile(path string, size int64, sum string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size() != size {
		return fmt.Errorf("%w: %s has %d bytes, want %d", ErrHashMismatch, path, st.Size(), size)
	}
	var h hash.Hash = sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, sum) {
		return fmt.Errorf("%w: SHA-256 of %s is %s, want %s", ErrHashMismatch, path, got, sum)
	}
	return nil
}

// errNotDownloaded is Apply's before Download.
var errNotDownloaded = errors.New("update: Apply before Download")
