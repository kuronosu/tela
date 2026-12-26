package video

import (
	"context"
	"fmt"
	"io"
	"io/fs"

	"github.com/kuronosu/tela/audio"
)

// Source is where a video comes from: [Path], [FS], [File], [Bytes], [Stream]
// or [Live] makes one, as those of package audio do, and it follows their
// rules. It is a comparable value, so it can be a prop and a dependency, and
// one made again on every build from the same arguments is the same source:
// [UsePlayer] does not load it again.
//
// The format of its data is recognized by its content, not by its name:
// WebM, Matroska, MP4 and IVF. The zero Source is none: a player of it waits
// for another.
type Source struct{ a audio.Source }

// Path is a file of the file systems registered with tela.Assets, with the
// paths of h.SrcPath: relative to their roots, searched in the order they
// were registered.
//
//	//go:embed clips
//	var clips embed.FS
//
//	func init() { tela.Assets(clips) }
//
//	p := video.UsePlayer(video.Path("clips/intro.webm"))
func Path(name string) Source { return Source{audio.Path(name)} }

// FS is the file name of fsys (an embed.FS, an os.DirFS...), without
// registering it with tela.Assets. A file that cannot seek, such as one of a
// zip archive, is read whole into memory.
func FS(fsys fs.FS, name string) Source {
	if fsys == nil {
		panic("video.FS(nil, ...): pass a file system, such as an embed.FS or os.DirFS(\"videos\")")
	}
	return Source{audio.FS(fsys, name)}
}

// File is a file of the computer, such as one that the user chose with
// desktop.OpenFile.
func File(path string) Source { return Source{audio.File(path)} }

// Bytes is an encoded video in memory, such as the data of a go:embed. The
// same slice, or one with the same content, is the same source. Do not change
// the slice afterwards.
func Bytes(data []byte) Source { return Source{audio.Bytes(data)} }

// Stream is a video that is read once, forward, as it comes: a film of the
// network, the output of a program. For a broadcast, use [Live].
//
// open is called when it is first to be played, not before, on a goroutine of
// the player's, and again when it is
// played again after its end; the context is done, and the reader closed, when
// the player does not want it any more. key identifies the stream, as the key
// of an element does: the URL is a good one. See audio.Stream.
//
// A stream plays WebM and Matroska as a live encoder writes them, IVF, and an MP4
// whose index comes first (ffmpeg's -movflags +faststart, or a fragmented
// one). An MP4 with its index at its end is kept in memory and starts once it is
// whole; with more than 64 MB before the index it fails with an error that wraps
// [ErrNotSeekable]. A player
// cannot seek in a stream, nor loop it.
func Stream(key string, open func(ctx context.Context) (io.ReadCloser, error)) Source {
	if open == nil {
		panic(fmt.Sprintf("video.Stream(%q, nil): pass the function that opens the stream, such as one that makes an HTTP request with its context and returns the body", key))
	}
	return Source{audio.Stream(key, open)}
}

// Live is a [Stream] of what goes on without the player: a broadcast, a
// camera. Pause ends the connection, with the context done and the reader
// closed, and Play opens another, so that what is shown is what is on now and
// nothing is open while it is paused. Its last frame stays until the first of
// the next connection, whose time starts at 0, also where the stream says
// another, as one that is joined in its middle does. See audio.Live.
func Live(key string, open func(ctx context.Context) (io.ReadCloser, error)) Source {
	if open == nil {
		panic(fmt.Sprintf("video.Live(%q, nil): pass the function that opens the connection, such as one that makes an HTTP request with its context and returns the body", key))
	}
	return Source{audio.Live(key, open)}
}

// IsZero reports whether s is the zero Source, which is no video.
func (s Source) IsZero() bool { return s.a.IsZero() }

// String describes the source for a message: the name of its file, the key of
// a stream.
func (s Source) String() string { return s.a.String() }
