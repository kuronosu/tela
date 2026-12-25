package audio

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
	"weak"

	"github.com/kuronosu/tela/internal/audio/link"
	"github.com/kuronosu/tela/internal/audio/system"
	"github.com/kuronosu/tela/internal/core"
)

// Source is where a sound comes from: [Path], [FS], [File], [Bytes], [Stream]
// or [Live] makes one. It is a comparable value, so it can be a prop and a
// dependency, and one made again on every build from the same arguments is the
// same source: [UsePlayer] does not load it again.
//
// The format of its data is recognized by its content, not by its name. The
// zero Source is none: a player of it waits for another.
type Source struct {
	kind sourceKind
	// name is the path, or the key of a Stream or a Live; data the bytes of Bytes.
	name, data string
	fsys       fs.FS
	stream     *streamSource
	// maker decodes the sound of the data instead of the player: that of a
	// video (package video, through link.With).
	maker *link.Maker
}

type sourceKind uint8

const (
	sourceNone sourceKind = iota
	sourcePath
	sourceFS
	sourceFile
	sourceBytes
	sourceStream
	sourceLive
)

// Path is a file of the file systems registered with tela.Assets, with the
// paths of h.SrcPath: relative to their roots, searched in the order they
// were registered.
//
//	//go:embed sounds
//	var sounds embed.FS
//
//	func init() { tela.Assets(sounds) }
//
//	p := audio.UsePlayer(audio.Path("sounds/intro.ogg"))
func Path(name string) Source { return Source{kind: sourcePath, name: name} }

// FS is the file name of fsys (an embed.FS, an os.DirFS...), without
// registering it with tela.Assets. A file that cannot seek, such as one of a
// zip archive, is read whole into memory.
func FS(fsys fs.FS, name string) Source {
	if fsys == nil {
		panic("audio.FS(nil, ...): pass a file system, such as an embed.FS or os.DirFS(\"music\")")
	}
	return Source{kind: sourceFS, name: name, fsys: comparableFS(fsys)}
}

// File is a file of the computer, such as one that the user chose with
// desktop.OpenFile.
func File(path string) Source { return Source{kind: sourceFile, name: path} }

// Bytes is an encoded sound in memory, such as the data of a go:embed. The
// same slice, or one with the same content, is the same source. Do not change
// the slice afterwards.
func Bytes(data []byte) Source {
	return Source{kind: sourceBytes, data: unsafe.String(unsafe.SliceData(data), len(data))}
}

// Stream is a sound that is read once, forward, as it comes: a song of the
// network, the output of a program. For a radio, use [Live].
//
// open is called when it is first to be played, not before, on a goroutine of
// the player's, and again when it is played again after its end. When the
// player does not want it any more the context is done and the reader is
// closed, also while it is being read, as the body of
// an HTTP response, a file or a pipe allows.
//
// key identifies the stream, as the key of an element does: two Streams with
// the same key are the same source, whatever their functions, of which the
// last one given is called. The URL is a good key.
//
//	song := audio.Stream(url, func(ctx context.Context) (io.ReadCloser, error) {
//	    req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
//	    if err != nil {
//	        return nil, err
//	    }
//	    res, err := http.DefaultClient.Do(req)
//	    if err != nil {
//	        return nil, err
//	    }
//	    if res.StatusCode != http.StatusOK {
//	        res.Body.Close()
//	        return nil, errors.New(res.Status)
//	    }
//	    return res.Body, nil
//	})
//
// A player cannot seek in one, and its duration is +Inf unless the data says
// it. Its reader need not return quickly: the player waits for it
// ([Player].Waiting).
//
// Paused, it stays open, and goes on later with what came next.
func Stream(key string, open func(ctx context.Context) (io.ReadCloser, error)) Source {
	if open == nil {
		panic(fmt.Sprintf("audio.Stream(%q, nil): pass the function that opens the stream, such as one that makes an HTTP request with its context and returns the body", key))
	}
	return streamOf(sourceStream, key, open)
}

// Live is a [Stream] of what goes on without the player: a radio, a camera.
// Pause ends the connection, with the context done and the reader closed, and
// Play opens another, so that what is heard is what is on now and nothing is
// open while it is paused.
//
//	radio := audio.UsePlayer(audio.Live(url, func(ctx context.Context) (io.ReadCloser, error) {
//	    ... // as the one of Stream
//	}))
//	h.Button(h.OnClick(radio.Toggle), h.Text("On / Off"))
//
// Its time starts over at 0 with each connection. Its Tags stay while it is
// paused, until those of the next one come, and so does its media session
// ([UseMediaSession]), whose keys turn it on again. If the connection ends by
// itself, it is the end of the sound, as that of a Stream.
func Live(key string, open func(ctx context.Context) (io.ReadCloser, error)) Source {
	if open == nil {
		panic(fmt.Sprintf("audio.Live(%q, nil): pass the function that opens the connection, such as one that makes an HTTP request with its context and returns the body", key))
	}
	return streamOf(sourceLive, key, open)
}

func streamOf(kind sourceKind, key string, open func(ctx context.Context) (io.ReadCloser, error)) Source {
	s := intern(streamKey{kind, key}, func() *streamSource { return &streamSource{} })
	s.open.Store(&open)
	return Source{kind: kind, name: key, stream: s}
}

// streamed reports whether s is read once, forward: a Stream or a Live.
func (s Source) streamed() bool { return s.stream != nil }

// IsZero reports whether s is the zero Source, which is no sound.
func (s Source) IsZero() bool { return s.kind == sourceNone }

// String describes the source for a message: the name of its file, the key of
// a stream.
func (s Source) String() string {
	switch s.kind {
	case sourceNone:
		return "no source"
	case sourceBytes:
		return fmt.Sprintf("%d bytes of data", len(s.data))
	}
	return s.name
}

// identity tells the source from others in another run of the app (tela dev).
func (s Source) identity() string {
	switch s.kind {
	case sourceBytes:
		h := fnv.New64a()
		io.WriteString(h, s.data)
		return fmt.Sprintf("bytes %d %x", len(s.data), h.Sum64())
	case sourceFS:
		return fmt.Sprintf("%T %s", s.fsys, s.name)
	}
	return fmt.Sprintf("%d %s", s.kind, s.name)
}

// streamSource is what the Sources of a Stream, or of a Live, with the same key
// share.
type streamSource struct {
	open atomic.Pointer[func(ctx context.Context) (io.ReadCloser, error)]
}

// uncomparableFS stands for a file system whose value cannot be compared with
// ==, such as the map of an fstest.MapFS: the same map is the same one.
type uncomparableFS struct{ fs.FS }

func comparableFS(fsys fs.FS) fs.FS {
	v := reflect.ValueOf(fsys)
	if v.Comparable() {
		return fsys
	}
	if v.Kind() != reflect.Map {
		panic(fmt.Sprintf("audio.FS: a %T cannot be compared with ==, so every build would load its file again; pass a pointer to one kept in a variable", fsys))
	}
	k := fsKey{v.Type(), v.Pointer()}
	return intern(k, func() *uncomparableFS { return &uncomparableFS{fsys} })
}

type (
	streamKey struct {
		kind sourceKind
		key  string
	}
	fsKey struct {
		typ reflect.Type
		ptr uintptr
	}
)

// interned holds, weakly, the one value of each key that something uses.
var interned = struct {
	sync.Mutex
	m map[any]any // weak.Pointer[T] by key
}{m: map[any]any{}}

// intern returns the value of the key, making it if nothing holds one.
func intern[T any](key any, make func() *T) *T {
	interned.Lock()
	defer interned.Unlock()
	if w, ok := interned.m[key].(weak.Pointer[T]); ok {
		if v := w.Value(); v != nil {
			return v
		}
	}
	v := make()
	w := weak.Make(v)
	interned.m[key] = w
	runtime.AddCleanup(v, func(key any) {
		interned.Lock()
		defer interned.Unlock()
		if interned.m[key] == any(w) {
			delete(interned.m, key)
		}
	}, key)
	return v
}

// open opens the source. The reader is an io.Seeker but for a stream.
func (s Source) open(ctx context.Context, sys *system.System) (io.ReadCloser, error) {
	switch s.kind {
	case sourcePath:
		f, err := core.OpenAsset(s.name)
		if err != nil {
			return nil, err
		}
		return seekable(f)
	case sourceFS:
		f, err := s.fsys.Open(strings.TrimPrefix(s.name, "/"))
		if err != nil {
			return nil, err
		}
		return seekable(f)
	case sourceFile:
		f, err := os.Open(s.name)
		if err != nil {
			return nil, err
		}
		return seekable(f)
	case sourceBytes:
		return struct {
			io.ReadSeeker
			io.Closer
		}{strings.NewReader(s.data), io.NopCloser(nil)}, nil
	case sourceStream, sourceLive:
		back := sys.Outside()
		r, err := (*s.stream.open.Load())(ctx)
		back()
		if err != nil {
			return nil, err
		}
		if r == nil {
			return nil, errors.New("the open function of the stream returned a nil reader and a nil error")
		}
		f := &forward{r: r, sys: sys}
		f.stop = context.AfterFunc(ctx, f.end)
		return f, nil
	}
	return nil, fmt.Errorf("the zero Source is no sound; make one with audio.Path, FS, File, Bytes, Stream or Live")
}

// seekable returns f, or its content in memory if it cannot seek.
func seekable(f fs.File) (io.ReadCloser, error) {
	if info, err := f.Stat(); err == nil && info.IsDir() {
		f.Close()
		return nil, fmt.Errorf("%s is a directory", info.Name())
	}
	if s, ok := f.(io.Seeker); ok {
		if _, err := s.Seek(0, io.SeekCurrent); err == nil {
			return f, nil
		}
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return Bytes(b).open(context.Background(), system.None)
}

// forward is the reader of a stream: it only reads, whatever else r can do.
type forward struct {
	r    io.ReadCloser
	sys  *system.System
	stop func() bool
	once sync.Once
	err  error
}

func (f *forward) Read(b []byte) (int, error) {
	back := f.sys.Outside()
	defer back()
	return f.r.Read(b)
}

func (f *forward) Close() error {
	f.stop()
	f.end()
	return f.err
}

// end closes the reader. The context's end calls it, which may be before open
// has set stop.
func (f *forward) end() {
	f.once.Do(func() { f.err = f.r.Close() })
}
