package iphone

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// maxRead is the most that one ReadDocument returns.
const maxRead = 16 << 20

// documents is an open connection to the Documents of an app; the zero value
// is none.
type documents struct {
	*afc
	bundleID string
}

func (d documents) close() {
	if d.afc != nil {
		d.afc.close()
	}
}

// ReadDocument reads a file of the app's Documents from an offset on, up to
// 16 MB of it, and returns also the file's size and when it was created. A
// size below the offset is a file that was cut; data is empty then. The error
// is os.ErrNotExist if there is no such file. The app needs
// UIFileSharingEnabled in its Info.plist.
//
// An app of Tela makes a new Documents/tela.log each time it starts, so
// another time of creation is another run of the app, however long the new
// log is already. If the phone does not tell when a file was created
// (st_birthtime), created is when it was last modified (st_mtime), which also
// changes as the file grows.
//
// It is made to be called over and over: the connection to the app's files
// stays open, and is opened again if it breaks.
func (c *Conn) ReadDocument(ctx context.Context, bundleID, name string, offset int64) (data []byte, size int64, created time.Time, err error) {
	fail := func(err error) ([]byte, int64, time.Time, error) { return nil, 0, time.Time{}, err }
	if !fs.ValidPath(name) || name == "." || offset < 0 {
		return fail(fmt.Errorf("%q from byte %d is not a file of the app's Documents: use a relative path, as tela.log", name, offset))
	}
	ctx, done := c.until(ctx)
	defer done()
	var docs documents
	select {
	case docs = <-c.docs:
	case <-ctx.Done():
		return fail(context.Cause(ctx))
	}
	defer func() { c.docs <- docs }()

	for {
		reused := docs.afc != nil && !docs.dead && docs.bundleID == bundleID
		if !reused {
			docs.close()
			docs = documents{}
			files, err := c.openDocuments(ctx, bundleID)
			if err != nil {
				return fail(err)
			}
			docs = documents{files, bundleID}
		}
		data, info, err := docs.tail(ctx, "/Documents/"+name, offset)
		switch {
		case errors.Is(err, afcNotFound):
			return fail(&fs.PathError{Op: "read", Path: "Documents/" + name, Err: os.ErrNotExist})
		case err != nil && docs.dead && reused && ctx.Err() == nil:
			continue // the connection broke since the last time
		case err != nil:
			return fail(err)
		}
		if info.birth.IsZero() {
			info.birth = info.modified
		}
		return data, info.size, info.birth, nil
	}
}

// tail reads a file from an offset on. The app may put a new file in its
// place at any moment: what it returns is all of the same one.
func (a *afc) tail(ctx context.Context, path string, offset int64) ([]byte, fileInfo, error) {
	info, err := a.info(ctx, path)
	for err == nil && info.size > offset {
		var handle uint64
		if handle, err = a.open(ctx, path, afcReadOnly); err != nil {
			break
		}
		// The one that opened is that of before only if it is there still.
		before := info
		if info, err = a.info(ctx, path); err != nil || !info.birth.Equal(before.birth) || info.size <= offset {
			if closeErr := a.closeFile(ctx, handle); err == nil {
				err = closeErr
			}
			continue
		}
		data, err := a.readAt(ctx, handle, offset, min(info.size-offset, maxRead))
		if closeErr := a.closeFile(ctx, handle); err == nil {
			err = closeErr
		}
		return data, info, err
	}
	return nil, info, err
}

// forgetDocuments closes the connection of ReadDocument.
func (c *Conn) forgetDocuments(ctx context.Context) error {
	select {
	case docs := <-c.docs:
		docs.close()
		c.docs <- documents{}
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// openDocuments connects to the Documents of an app. house_arrest, which
// opens them, becomes AFC on the same connection.
func (c *Conn) openDocuments(ctx context.Context, bundleID string) (*afc, error) {
	l, err := c.service(ctx, "com.apple.mobile.house_arrest")
	if err != nil {
		return nil, err
	}
	answer, err := l.ask(ctx, answerWait, dict{"Command": "VendDocuments", "Identifier": bundleID})
	if err != nil {
		l.close()
		return nil, err
	}
	if refusal, ok := answer["Error"]; ok {
		l.close()
		return nil, c.documentsError(ctx, bundleID, text(refusal))
	}
	return &afc{link: l}, nil
}

// documentsError explains why the phone does not open an app's Documents. Its
// own answer is the same for an app that is not there and one that does not
// share its files.
func (c *Conn) documentsError(ctx context.Context, bundleID, said string) error {
	apps, err := c.lookup(ctx, bundleID)
	if err != nil {
		return fmt.Errorf("the phone did not open the files of %s (%s): unlock it and try again", bundleID, said)
	}
	app, ok := apps[bundleID].(dict)
	if !ok {
		return fmt.Errorf("the phone does not have the app %s (%s): install it first", bundleID, said)
	}
	if shares, _ := app["UIFileSharingEnabled"].(bool); !shares {
		return fmt.Errorf("%s does not share its files (%s): build it with UIFileSharingEnabled in its Info.plist and install it again", bundleID, said)
	}
	return fmt.Errorf("the phone did not open the files of %s (%s): install the app again", bundleID, said)
}

// lookup asks for the installed app with an ID.
func (c *Conn) lookup(ctx context.Context, bundleID string) (dict, error) {
	l, err := c.service(ctx, "com.apple.mobile.installation_proxy")
	if err != nil {
		return nil, err
	}
	defer l.close()
	answer, err := l.ask(ctx, answerWait, dict{
		"Command": "Lookup",
		"ClientOptions": dict{
			"BundleIDs":        []any{bundleID},
			"ReturnAttributes": []any{"CFBundleIdentifier", "UIFileSharingEnabled"},
		},
	})
	if err != nil {
		return nil, err
	}
	found, ok := answer["LookupResult"].(dict)
	if !ok {
		return nil, errors.New("the phone did not look for the app")
	}
	return found, nil
}
