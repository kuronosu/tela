//go:build linux

package pipewire

import (
	"bytes"
	"cmp"
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/unix"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/convert"
)

const (
	typeInterface       = "PipeWire:Interface:"
	interfaceNode       = typeInterface + "Node"
	interfaceClientNode = typeInterface + "ClientNode"
)

// maxNodes is how many cameras are followed: more are not a computer's.
const maxNodes = 256

// registry follows the cameras of a server.
type registry struct {
	c       *conn
	changed func()

	mu    sync.Mutex
	tells bool
	nodes map[uint32]*node
}

// node is a camera, a node of the server's.
type node struct {
	r      *registry
	id     uint32 // of the server
	proxy  uint32
	serial string

	// Of r.mu.
	props   map[string]string
	formats []object
	told    bool // its info came
	state   int32
	gone    bool
	lost    func(error) // called once, when it goes or stops working
}

// newRegistry follows the cameras. Once tell was called it calls changed, on the
// goroutine of the connection, when one comes, goes or gets a name.
func newRegistry(c *conn, changed func()) *registry {
	r := &registry{c: c, changed: changed, nodes: map[uint32]*node{}}
	c.create(idCore, coreGetRegistry, r, func(w *builder) { w.int(3) }) // PW_VERSION_REGISTRY
	return r
}

func (r *registry) refused(*remoteError) {}

func (r *registry) event(m *message) error {
	switch m.op {
	case registryGlobal:
		id, _, kind, _ := m.int(), m.int(), m.string(), m.int()
		props := m.dict()
		if m.err != nil || kind != interfaceNode || props["media.class"] != "Video/Source" || props["media.role"] != "Camera" {
			return nil
		}
		n := &node{r: r, id: id, serial: props["object.serial"], props: props}
		r.mu.Lock()
		skip := r.nodes[id] != nil || len(r.nodes) == maxNodes
		r.mu.Unlock()
		if skip {
			return nil
		}
		// The rest of its properties come in its info.
		n.proxy = r.c.create(m.of, registryBind, n, func(w *builder) {
			w.int(id)
			w.string(interfaceNode)
			w.int(3) // PW_VERSION_NODE
		})
		r.mu.Lock() // list may be running, and needs its proxy
		r.nodes[id] = n
		r.mu.Unlock()
	case registryGlobalRemove:
		id := m.int()
		r.mu.Lock()
		n := r.nodes[id]
		delete(r.nodes, id)
		r.mu.Unlock()
		if n != nil && m.err == nil {
			n.end(nil)
			r.say()
		}
	}
	return nil
}

func (r *registry) tell() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tells = true
}

func (r *registry) say() {
	r.mu.Lock()
	tells := r.tells
	r.mu.Unlock()
	if tells {
		r.changed()
	}
}

// end is where a camera goes, or stops working for a reason.
func (n *node) end(why error) {
	n.r.mu.Lock()
	n.gone = n.gone || why == nil
	lost := n.lost
	n.lost = nil
	n.r.mu.Unlock()
	if lost != nil {
		lost(why)
	}
}

func (n *node) refused(*remoteError) {} // it has no formats to tell, and the stream says the rest

func (n *node) event(m *message) error {
	switch m.op {
	case nodeInfo:
		m.int()  // its ID
		m.int()  // the most ports that it takes
		m.int()  // and gives
		m.long() // what changed
		m.int()  // the ports that it has
		m.int()
		state, why := int32(m.id()), m.string()
		props := m.dict()
		if m.err != nil {
			return m.err
		}
		n.r.mu.Lock()
		before := n.info()
		if len(n.props) < maxDict {
			maps.Copy(n.props, props)
		}
		changed := !n.told || n.info() != before
		fails := state == stateError && n.state != stateError
		n.told, n.state = true, state
		n.r.mu.Unlock()
		if fails {
			n.end(&remoteError{errnoOf(why), why})
		}
		if changed {
			n.r.say()
		}
	case nodeParam:
		m.int() // the number of the question
		param := m.id()
		m.int() // its index
		m.int() // the next one
		if len(m.b) > maxFormat {
			return m.err
		}
		m.b = bytes.Clone(m.b)
		if o := m.object(); m.err == nil && param == paramEnumFormat && o.kind == objectFormat {
			n.r.mu.Lock()
			if len(n.formats) < maxModes {
				n.formats = append(n.formats, o)
			}
			n.r.mu.Unlock()
		}
	}
	return m.err
}

// stateError is that of a node that does not work: PW_NODE_STATE_ERROR.
const stateError = -1

// errnoOf finds in the error of a node the one of the system, which it has only in
// words.
func errnoOf(says string) unix.Errno {
	for _, e := range []unix.Errno{unix.EBUSY, unix.EACCES, unix.EPERM, unix.ENODEV, unix.ENOENT} {
		if strings.Contains(strings.ToLower(says), e.Error()) {
			return e
		}
	}
	return unix.EIO
}

// info is what the app knows of the camera. r.mu is held.
func (n *node) info() device.Info {
	p := n.props
	i := device.Info{
		// Its name has the place of the camera in the computer, which is the same after
		// a restart. The other numbers are not.
		ID:   Prefix + cmp.Or(p["node.name"], p["object.path"], n.serial),
		Name: cmp.Or(strings.TrimSpace(p["node.description"]), p["node.nick"], p["node.name"], "Camera"),
	}
	switch p["api.libcamera.location"] {
	case "front":
		i.Side = device.Front
	case "back":
		i.Side = device.Back
	}
	return i
}

// videoNodes are the names of the nodes of Video4Linux, video0, that the camera is made
// of. r.mu is held.
func (n *node) videoNodes() (names []string) {
	if path := n.props["api.v4l2.path"]; path != "" {
		names = append(names, filepath.Base(path))
	}
	// The numbers of its devices, in an array or, in older versions, with spaces.
	for _, f := range strings.FieldsFunc(n.props["device.devids"], func(r rune) bool { return r < '0' || r > '9' }) {
		dev, err := strconv.ParseUint(f, 10, 64)
		if err != nil {
			continue
		}
		link, err := filepath.EvalSymlinks("/sys/dev/char/" + strconv.Itoa(int(unix.Major(dev))) + ":" + strconv.Itoa(int(unix.Minor(dev))))
		if err == nil {
			names = append(names, filepath.Base(link))
		}
	}
	return names
}

// camera is one of the list.
type camera struct {
	device.Info
	*node
	api   string   // what the server has it from
	nodes []string // see videoNodes
}

// settle waits until the cameras that there are came, with what they are.
func (r *registry) settle(ctx context.Context) error {
	// The first answer comes after the cameras, and the second after what they are.
	for range 2 {
		if err := r.c.sync(ctx); err != nil {
			return err
		}
	}
	return nil
}

// list returns the cameras. The one that the session manager prefers is the first.
func (r *registry) list() []camera {
	r.mu.Lock()
	defer r.mu.Unlock()
	var list []camera
	for _, n := range r.nodes {
		list = append(list, camera{n.info(), n, n.props["device.api"], n.videoNodes()})
	}
	priority := func(c camera) int {
		p, _ := strconv.Atoi(c.props["priority.session"])
		return p
	}
	slices.SortFunc(list, func(a, b camera) int {
		return cmp.Or(cmp.Compare(priority(b), priority(a)), cmp.Compare(a.id, b.id))
	})
	return list
}

// modes asks a camera what it gives. known is false if it does not say.
func (n *node) modes(ctx context.Context, wish convert.Mode) (list []mode, known bool, err error) {
	n.r.c.send(n.proxy, nodeEnumParams, func(w *builder) {
		w.int(1)
		w.id(paramEnumFormat)
		w.int(0, none) // from the first, as many as there are
		w.none()       // of any kind
	})
	if err := n.r.c.sync(ctx); err != nil {
		return nil, false, err
	}
	n.r.mu.Lock()
	defer n.r.mu.Unlock()
	for _, o := range n.formats {
		list = modes(list, o, wish)
	}
	return list, len(n.formats) > 0, nil
}

// follow calls lost when the camera goes, for no reason, or stops working.
func (n *node) follow(lost func(error)) {
	n.r.mu.Lock()
	gone := n.gone
	n.lost = lost
	n.r.mu.Unlock()
	if gone {
		lost(nil)
	}
}
