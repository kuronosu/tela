//go:build linux

package x11

import (
	"encoding/binary"
	"strconv"

	"github.com/kuronosu/tela/internal/platform/x11/internal/xgb/xproto"
)

// XSETTINGS (the freedesktop specification, 0.5): the desktop's settings daemon
// owns the selection _XSETTINGS_S<screen> and keeps the settings in the property
// _XSETTINGS_SETTINGS of the owner's window. Only the cursor theme is read. A
// daemon that starts later or is replaced is told by XFixes; without it, the one
// of the start is followed.

const (
	xsettingInteger = 0
	xsettingString  = 1
	xsettingColor   = 2
)

// watchXSettings starts to follow the settings, at the first call.
func (b *Backend) watchXSettings() {
	t := &b.theme
	if t.watched {
		return
	}
	t.watched = true
	t.selection = b.atom("_XSETTINGS_S" + strconv.Itoa(b.screenNum))
	t.settings = b.atom("_XSETTINGS_SETTINGS")
	b.xs.watchSelection(t.selection) // before reading the owner: no change is missed
	b.findXSettings()
}

// findXSettings follows the current owner of the selection.
func (b *Backend) findXSettings() {
	t := &b.theme
	t.owner = 0
	if t.selection != 0 {
		t.owner = b.xs.owner(t.selection)
	}
	if t.owner != 0 {
		b.xs.selectInput(t.owner, xproto.EventMaskPropertyChange) // before reading them
	}
	b.readXSettings()
}

func (b *Backend) readXSettings() {
	t := &b.theme
	t.xsettings = cursorChoice{}
	if t.owner == 0 {
		return
	}
	if p, ok := b.xs.property(t.owner, t.settings, false); ok && p.format == 8 {
		t.xsettings = cursorFromXSettings(p.data)
	}
}

// xsettingsOwnerChanged handles a new daemon, or the end of one.
func (b *Backend) xsettingsOwnerChanged(ev selectionNotify) {
	if b.theme.watched && ev.selection == b.theme.selection {
		b.findXSettings()
		b.updateCursors()
	}
}

// cursorFromXSettings returns Gtk/CursorThemeName and Gtk/CursorThemeSize, ""
// and 0 if they are absent. The property has the byte order, 3 bytes of padding,
// a serial and the number of settings; a setting, its type, a byte of padding,
// the length of its name, the name, a serial and the value. Texts are padded to
// 4 bytes.
func cursorFromXSettings(data []byte) (c cursorChoice) {
	if len(data) < 12 {
		return c
	}
	var order binary.ByteOrder = binary.LittleEndian
	if data[0] == 1 {
		order = binary.BigEndian
	}
	n, rest := order.Uint32(data[8:]), data[12:]
	// next takes n bytes and their padding; none is left if they are not there.
	next := func(n uint32) []byte {
		padded := (uint64(n) + 3) &^ 3
		if uint64(len(rest)) < padded {
			rest = nil
			return nil
		}
		b := rest[:n]
		rest = rest[padded:]
		return b
	}
	for ; n > 0 && len(rest) > 0; n-- {
		head := next(4)
		if head == nil {
			return c
		}
		name := string(next(uint32(order.Uint16(head[2:]))))
		next(4) // serial
		value := next(4)
		if value == nil {
			return c
		}
		switch head[0] {
		case xsettingInteger:
			if name == "Gtk/CursorThemeSize" {
				c.size = int(int32(order.Uint32(value)))
			}
		case xsettingString:
			if s := next(order.Uint32(value)); name == "Gtk/CursorThemeName" {
				c.theme = string(s)
			}
		case xsettingColor:
			next(4)
		default:
			return c // of an unknown length
		}
	}
	return c
}
