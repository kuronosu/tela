//go:build linux

package pulse

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kuronosu/tela/internal/audio/device"
)

// address is a server to try.
type address struct{ network, addr string }

// servers returns the addresses of the sound server, in order: those of
// PULSE_SERVER, or the user's socket and the system's.
func servers() []address {
	if s := os.Getenv("PULSE_SERVER"); s != "" {
		return parseServers(s)
	}
	var out []address
	if dir := os.Getenv("PULSE_RUNTIME_PATH"); dir != "" {
		out = append(out, address{"unix", filepath.Join(dir, "native")})
	}
	run := os.Getenv("XDG_RUNTIME_DIR")
	if run == "" {
		run = "/run/user/" + strconv.Itoa(os.Getuid())
	}
	return append(out,
		address{"unix", filepath.Join(run, "pulse", "native")},
		address{"unix", "/run/pulse/native"}) // a system-wide server
}

// parseServers parses a server string: addresses separated by spaces, each
// with the machine it is for before it in braces, if any. See
// https://www.freedesktop.org/wiki/Software/PulseAudio/Documentation/User/ServerStrings/
func parseServers(s string) []address {
	var out []address
	for _, a := range strings.Fields(s) {
		if strings.HasPrefix(a, "{") {
			machine, rest, ok := strings.Cut(a[1:], "}")
			if !ok || !thisMachine(machine) {
				continue
			}
			a = rest
		}
		switch {
		case a == "":
		case a[0] == '/':
			out = append(out, address{"unix", a})
		case strings.HasPrefix(a, "unix:"):
			out = append(out, address{"unix", a[5:]})
		case strings.HasPrefix(a, "tcp4:"), strings.HasPrefix(a, "tcp6:"):
			out = append(out, address{a[:4], withPort(a[5:])})
		default:
			out = append(out, address{"tcp", withPort(strings.TrimPrefix(a, "tcp:"))})
		}
	}
	return out
}

func withPort(a string) string {
	if _, _, err := net.SplitHostPort(a); err == nil {
		return a
	}
	return net.JoinHostPort(strings.Trim(a, "[]"), "4713")
}

// thisMachine tells whether a server string's machine is this one, by its
// D-Bus machine ID or its name.
func thisMachine(s string) bool {
	if id, err := os.ReadFile("/etc/machine-id"); err == nil && strings.TrimSpace(string(id)) == s {
		return true
	}
	host, err := os.Hostname()
	return err == nil && host == s
}

// cookie returns the secret that a server asks of clients it does not know by
// their user: 256 bytes, zeros when there is none, which a server on the
// user's own socket accepts.
func cookie() []byte {
	var files []string
	if f := os.Getenv("PULSE_COOKIE"); f != "" {
		files = append(files, f)
	}
	home, _ := os.UserHomeDir()
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	files = append(files, filepath.Join(config, "pulse", "cookie"), filepath.Join(home, ".pulse-cookie"))
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil && len(b) == cookieSize {
			return b
		}
	}
	return make([]byte, cookieSize)
}

// dial connects to the first server that answers and introduces the app. Its
// error wraps device.ErrNoDevice.
func dial(app, appID string) (*conn, error) {
	var errs []error
	for _, a := range servers() {
		nc, err := net.DialTimeout(a.network, a.addr, 3*time.Second)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		c := newConn(nc)
		if err := c.hello(app, appID); err != nil {
			c.close(err)
			errs = append(errs, fmt.Errorf("%s: %w", a.addr, err))
			continue
		}
		return c, nil
	}
	err := errors.Join(errs...)
	if err == nil {
		err = errors.New("no sound server is running")
	}
	return nil, fmt.Errorf("%w: %w; install or start PipeWire with pipewire-pulse (systemctl --user start pipewire-pulse), or PulseAudio", device.ErrNoDevice, err)
}

func (c *conn) hello(app, appID string) error {
	var version uint32
	err := c.call(cmdAuth, callTimeout, func(p *packet) {
		p.u32(protocolVersion) // without the flags of shared memory
		p.arbitrary(cookie())
	}, func(m *message) { version = m.u32() & versionMask })
	if errors.Is(err, errAccess) {
		return fmt.Errorf("%w (its cookie, ~/.config/pulse/cookie or PULSE_COOKIE, is not this server's)", err)
	}
	if err != nil {
		return err
	}
	if version < minVersion {
		return fmt.Errorf("the sound server speaks version %d of the protocol; PulseAudio 1.0 (version %d) or later is needed", version, minVersion)
	}
	c.version.Store(min(version, protocolVersion))
	exe, _ := os.Executable()
	if app == "" {
		app = filepath.Base(exe)
	}
	host, _ := os.Hostname()
	return c.call(cmdSetClientName, callTimeout, func(p *packet) {
		p.props([]prop{
			{"application.name", app},
			{"application.id", appID},
			{"application.icon_name", appID}, // the icon of its desktop entry
			{"application.process.id", strconv.Itoa(os.Getpid())},
			{"application.process.binary", filepath.Base(exe)},
			{"application.process.host", host},
		})
	}, nil)
}
