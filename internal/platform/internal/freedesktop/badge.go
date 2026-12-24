//go:build linux

package freedesktop

import (
	"hash/fnv"
	"strconv"

	"github.com/godbus/dbus/v5"

	"github.com/kuronosu/tela/internal/platform"
)

// The number on the app's icon (ADR-375): Unity's LauncherEntry, a signal that
// whoever shows the icons listens to, for the app's desktop entry. KDE's task
// manager, Dash to Dock and Ubuntu's dock, Plank and others do; GNOME's own dash
// and most bars do not.
//
// Nobody answers it, so nobody can tell whether it is seen: it is an error only
// without a session bus. Those that show it take it away when the connection
// that sent it closes, so it is the main one, which lasts as long as the app. One
// that starts later learns it at the next SetBadge.

const ifaceLauncherEntry = "com.canonical.Unity.LauncherEntry"

var _ platform.BadgeDesktop = (*Desktop)(nil)

// SetBadge: see platform.BadgeDesktop.
func (d *Desktop) SetBadge(app platform.HandlerApp, n int) error {
	platform.CheckHandlerApp("SetBadge", app, false)
	platform.CheckBadge(n)
	conn, err := d.bus()
	if err != nil {
		return err
	}
	uri := "application://" + app.ID + ".desktop"
	h := fnv.New32a() // libunity's path has a hash of the URI too
	h.Write([]byte(uri))
	path := dbus.ObjectPath("/com/canonical/unity/launcherentry/" + strconv.FormatUint(uint64(h.Sum32()), 10))
	if err := conn.Emit(path, ifaceLauncherEntry+".Update", uri, map[string]dbus.Variant{
		"count":         dbus.MakeVariant(int64(n)),
		"count-visible": dbus.MakeVariant(n > 0),
	}); err != nil {
		return unsupported("cannot send the badge (%v)", err)
	}
	return nil
}
