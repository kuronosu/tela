package web

import (
	"bytes"
	"io"
	"reflect"
	"strings"

	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/wire"
)

// File is a file in the request of a function, which a form of [SubmitTo] fills
// from the kit.FileInput with its name:
//
//	type Report struct {
//	    What  string   `json:"what"`
//	    Photo web.File `json:"photo"`
//	}
//
//	var Send = web.Mutation[Report, web.None]("report.send", web.MaxRequest(10<<20))
//
//	// In the form.
//	kit.FileInput{Name: "photo"}
//
//	// On the server.
//	Send.Handle(func(ctx context.Context, r Report) (web.None, error) {
//	    f, err := r.Photo.Open()
//	    if err != nil {
//	        return web.None{}, err // nobody chose one, for example
//	    }
//	    defer f.Close()
//	    ...
//	})
//
// The files count in the [MaxRequest] of the function, 1 MB unless it says
// another. From a form that a browser sends by itself, those over 1 MB in all
// wait in the server's folder for temporary files, until the handler returns. A
// program sends them in the JSON of the call, where they take a third more, and
// both ends have them in memory: for a large one use [Fetch] and [Handle].
type File struct {
	// Name is the file's name for who sent it, without folders, and "" when there
	// is no file. It says nothing for sure of what is in the file, and two may have
	// the same: do not save one by it.
	Name string

	from *fileSource
}

// fileSource is where the content of a File is.
type fileSource struct {
	open func() (io.ReadSeekCloser, error)
	d    *decl // whose limit it has when it is encoded; nil for none
}

// NewFile returns a file with a content, to call a function with one without a
// form.
func NewFile(name string, content []byte) File {
	return File{fileName(name), &fileSource{open: func() (io.ReadSeekCloser, error) {
		return readCloser{bytes.NewReader(content)}, nil
	}}}
}

type readCloser struct{ *bytes.Reader }

func (readCloser) Close() error { return nil }

// Open opens the content, from its start each time. Without a file it fails with
// an [Invalid] error. A handler opens it before it returns.
func (f File) Open() (io.ReadSeekCloser, error) {
	if f.from == nil {
		return nil, Errorf(Invalid, "no file was chosen")
	}
	return f.from.open()
}

// fileName returns the last part of name, in the paths of any system.
func fileName(name string) string {
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	if name == "." || name == ".." || name == "" {
		return "file"
	}
	return name
}

// fileJSON is a File in the JSON of a call.
type fileJSON struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

// MarshalJSON writes the name and the content.
func (f File) MarshalJSON() ([]byte, error) {
	if f.from == nil {
		return []byte("null"), nil
	}
	r, err := f.from.open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	if d := f.from.d; d != nil { // before it is read
		if n, err := r.Seek(0, io.SeekEnd); err == nil && n > d.maxRequest {
			return nil, d.tooLarge()
		}
		if _, err := r.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return wire.Marshal(fileJSON{f.Name, b})
}

// UnmarshalJSON reads what MarshalJSON writes.
func (f *File) UnmarshalJSON(b []byte) error {
	var in *fileJSON
	if err := wire.Unmarshal(b, &in); err != nil {
		return err
	}
	*f = File{}
	if in != nil {
		*f = NewFile(in.Name, in.Data)
	}
	return nil
}

// formOf returns the form that the request of d is.
func (d *decl) formOf() (*wire.Form, error) { return wire.FormOf(d.req, reflect.TypeFor[File]()) }

// putFiles puts the files of a form in the request that req points to.
func (d *decl) putFiles(files []core.FormField, req any) error {
	if len(files) == 0 {
		return nil
	}
	form, err := d.formOf()
	if err != nil {
		return err
	}
	for _, f := range files {
		form.Put(req, f.Name, File{fileName(f.File.Name), &fileSource{f.File.Open, d}})
	}
	return nil
}
