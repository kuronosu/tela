package assoc

import (
	"os"
	"path/filepath"
	"strings"
)

// The D-Bus service file of a Linux app, dbus-1/services/<ID>.service in a
// data directory: with it the bus starts the app for a call to its name, which
// is how a click on a notification reaches an app that ended (ADR-432). The
// packages install one, and RegisterApp writes the user's.
//
// The desktop entry does not say DBusActivatable=true. The desktops find the
// service without it, and with it a launcher would call the app that runs
// instead of starting its Exec: no second window of an app that is not a single
// instance, no command line, and no tasks (their Exec would not run either).

// serviceMark is the first line of the service files RegisterApp writes: it
// replaces and removes no other.
const serviceMark = "# Written by Tela (platform.Associations)"

// ValidBusName reports whether s is a valid well-known D-Bus name: at
// most 255 bytes, two or more '.'-separated elements of ASCII letters,
// digits, '_' and '-', none empty or starting with a digit.
func ValidBusName(s string) bool {
	if s == "" || len(s) > 255 {
		return false
	}
	elems := strings.Split(s, ".")
	if len(elems) < 2 {
		return false
	}
	for _, e := range elems {
		if e == "" || e[0] >= '0' && e[0] <= '9' {
			return false
		}
		for i := 0; i < len(e); i++ {
			c := e[i]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
				return false
			}
		}
	}
	return true
}

// DBusService returns the service file of the app id, which runs the program
// exe (an absolute path: the bus searches no PATH) with args; nil when id is
// no bus name, as "notes" is not.
func DBusService(id, exe string, args ...string) []byte {
	if !ValidBusName(id) {
		return nil
	}
	words := []string{}
	for _, a := range append([]string{exe}, args...) {
		// A desktop entry's quoting, without its field codes.
		words = append(words, strings.ReplaceAll(quoteExecArg(a), "%%", "%"))
	}
	return []byte("[D-BUS Service]\nName=" + id + "\nExec=" + escapeValue(strings.Join(words, " ")) + "\n")
}

func servicePath(dataDir, id string) string {
	return filepath.Join(dataDir, "dbus-1", "services", id+".service")
}

// DBusServiceInstalled reports whether a data directory of dirs has the
// service file of the app id.
func DBusServiceInstalled(dirs LinuxDirs, id string) bool {
	if !ValidBusName(id) {
		return false
	}
	for _, dir := range append([]string{dirs.DataHome}, dirs.DataDirs...) {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(servicePath(dir, id)); err == nil {
			return true
		}
	}
	return false
}

// serviceChange returns the change that makes data (nil: none) the user's
// service file of id: none when it is so already, or when the file is not one
// of RegisterApp's.
func (l *linuxAssoc) serviceChange(id string, data []byte) []change {
	path := servicePath(l.dirs.DataHome, id)
	old, err := readMaybe(path)
	if err != nil || old != nil && !strings.HasPrefix(string(old), serviceMark) {
		return nil
	}
	if data != nil {
		data = append([]byte(serviceMark+": the bus starts the app for a\n# click on one of its notifications. UnregisterApp removes it.\n"), data...)
	}
	if string(old) == string(data) {
		return nil
	}
	return []change{{path, data}}
}
