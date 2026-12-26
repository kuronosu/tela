//go:build !js

package web

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"os"

	"github.com/kuronosu/tela/internal/core"
)

// The forms with files that a browser sends by itself (File, ADR-438).

const (
	// filesType is the type of such a form.
	filesType = "multipart/form-data"
	// filesInMemory is how much of the files of a form is not on the disk.
	filesInMemory = 1 << 20
	// readPast is how much of a form that is too large is read and left: a
	// browser shows no answer before it sent the whole form, but an error of its
	// own, and the visitor would lose what was typed.
	readPast = 64 << 20
	// maxParts is how many fields a form has at most, as in package multipart.
	maxParts = 1000
)

var errPast = errors.New("the form is much too large")

// upTo reads until max bytes in all, and fails then.
type upTo struct {
	io.Reader
	left int64
}

func (r *upTo) Read(p []byte) (int, error) {
	if r.left <= 0 {
		return 0, errPast
	}
	n, err := r.Reader.Read(p[:min(int64(len(p)), r.left)])
	r.left -= int64(n)
	return n, err
}

// readFiles is readForm for a form with files. It keeps them only for who has a
// token, and until sentForm.removeFiles.
func (h *handler) readFiles(w *clientWriter, r *http.Request, boundary string) (d *decl, sent *sentForm, _ *Error) {
	in := &upTo{r.Body, readPast}
	parts := multipart.NewReader(in, boundary)
	broken := func() (*decl, *sentForm, *Error) {
		w.Header().Set("Connection", "close")
		return nil, sent, Errorf(Invalid, "The form did not arrive whole.")
	}
	// As in readForm, the first field names the function.
	p, err := parts.NextPart()
	if err != nil {
		return broken()
	}
	key := ""
	if p.FormName() == core.FormKey {
		b, _ := io.ReadAll(io.LimitReader(p, 512))
		key = string(b)
	}
	d, sent, e := formNamed(key)
	if e != nil {
		w.Header().Set("Connection", "close")
		return nil, nil, e
	}
	in.left += d.maxRequest
	left, memory := d.maxRequest, int64(filesInMemory)
	keep := isTokenOf(sent.token, h.formSecret(r))
	for range maxParts {
		p, err := parts.NextPart()
		if err == io.EOF {
			if left < 0 {
				return d, sent, d.tooLarge()
			}
			return d, sent, nil
		}
		if err == nil {
			err = sent.read(p, keep, &left, &memory)
		}
		var disk *os.PathError
		switch {
		case err == nil:
		case errors.Is(err, errPast):
			w.Header().Set("Connection", "close") // and does not wait for the rest
			return d, sent, d.tooLarge()
		case errors.As(err, &disk):
			slog.Error("web: a file of a form for "+d.name+" was not kept", "error", err)
			w.Header().Set("Connection", "close")
			return d, sent, Errorf(Internal, "The file could not be kept.")
		default:
			return broken()
		}
	}
	w.Header().Set("Connection", "close")
	return d, sent, d.tooLarge()
}

// read adds the field p. left is what the form may still have, less than zero
// once it had more: then its files are read and left, and its texts are for the
// page that says so. memory is what its files may still have of it.
func (s *sentForm) read(p *multipart.Part, keep bool, left, memory *int64) error {
	name, file := p.FormName(), p.FileName()
	if name == "" || file == "" && p.Header.Get("Content-Type") != "" { // a field without a file
		_, err := io.Copy(io.Discard, p)
		return err
	}
	*left -= int64(len(name) + len(file)) // each may have megabytes too
	if file == "" {
		b, err := io.ReadAll(io.LimitReader(p, max(*left, filesInMemory)+1))
		if *left -= int64(len(b)); err == nil && *left >= -filesInMemory {
			s.add(name, string(b))
		}
		if err == nil {
			_, err = io.Copy(io.Discard, p)
		}
		return err
	}
	if !keep || *left < 0 {
		_, err := io.Copy(io.Discard, p)
		return err
	}

	var b bytes.Buffer
	n, err := io.CopyN(&b, p, min(*left, *memory)+1)
	open := func() (io.ReadSeekCloser, error) { return readCloser{bytes.NewReader(b.Bytes())}, nil }
	if err == nil && n <= *left { // more than fits in the memory
		var path string
		path, n, err = s.toDisk(io.MultiReader(&b, io.LimitReader(p, *left-n+1)))
		open = func() (io.ReadSeekCloser, error) { return os.Open(path) }
	} else {
		*memory -= n
	}
	if err != nil && err != io.EOF {
		return err
	}
	if *left -= n; *left < 0 {
		_, err := io.Copy(io.Discard, p)
		return err
	}
	s.Fields = append(s.Fields, core.FormField{Name: name, File: &core.FormFile{Name: file, Open: open}})
	return nil
}

// toDisk writes a temporary file.
func (s *sentForm) toDisk(r io.Reader) (path string, n int64, err error) {
	f, err := os.CreateTemp("", "tela-form-")
	if err != nil {
		return "", 0, err
	}
	s.temp = append(s.temp, f.Name())
	n, err = io.Copy(f, r)
	return f.Name(), n, errors.Join(err, f.Close())
}

// removeFiles removes the files of the form, when its function returned.
func (s *sentForm) removeFiles() {
	for _, path := range s.temp {
		if err := os.Remove(path); err != nil {
			slog.Error("web: a file of a form was not removed", "error", err)
		}
	}
}
