//go:build cgobindings

package uikit

import (
	"errors"
	"net"
	"os"
	"sync"
	"time"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/platform/internal/network"
)

// Go has the system look for the addresses of a host on iOS, but asks the
// servers of /etc/resolv.conf for the other records (MX, NS, SRV, TXT), and
// iOS has no such file. The queries that Go's resolver makes go to the system's
// libresolv, which knows the servers (resolv.h). Hosts are still looked for as
// before: the resolver has no PreferGo.
func init() { net.DefaultResolver.Dial = network.Dial(resolve) }

// resState is a struct __res_state, of 552 bytes (internal/syscall/unix has the
// same).
type resState [69]uintptr

var libresolv = sync.OnceValues(func() (f struct {
	init  func(*resState) int32
	send  func(state *resState, query *byte, length int32, answer *byte, size int32) int32
	close func(*resState)
}, err error) {
	lib, err := purego.Dlopen("/usr/lib/libresolv.9.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return f, err
	}
	for name, fn := range map[string]any{"res_9_ninit": &f.init, "res_9_nsend": &f.send, "res_9_nclose": &f.close} {
		p, err := purego.Dlsym(lib, name)
		if err != nil {
			return f, err
		}
		purego.RegisterFunc(fn, p)
	}
	return f, nil
})

// resolve gives a DNS query to the system and waits for the answer. The system's
// call has no deadline of ours: it ends by itself later.
func resolve(query []byte, until time.Time) ([]byte, error) {
	lib, err := libresolv()
	if err != nil {
		return nil, err
	}
	type reply struct {
		answer []byte
		err    error
	}
	done := make(chan reply, 1)
	go func() {
		state := new(resState)
		if lib.init(state) != 0 {
			done <- reply{err: errors.New("uikit: DNS: res_ninit failed")}
			return
		}
		defer lib.close(state)
		answer := make([]byte, 64<<10)
		n := int(lib.send(state, &query[0], int32(len(query)), &answer[0], int32(len(answer))))
		if n <= 0 || n > len(answer) {
			done <- reply{err: errors.New("uikit: DNS: no server answered")}
			return
		}
		done <- reply{answer: answer[:n]}
	}()
	var late <-chan time.Time
	if !until.IsZero() {
		t := time.NewTimer(time.Until(until))
		defer t.Stop()
		late = t.C
	}
	select {
	case r := <-done:
		return r.answer, r.err
	case <-late:
		return nil, os.ErrDeadlineExceeded
	}
}
