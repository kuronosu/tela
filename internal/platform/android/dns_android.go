//go:build android && cgobindings

package android

import "C"

import (
	"context"
	"net"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Names of hosts and certificates, for every user of net and net/http in the
// app, with no change in it.
//
// Go looks names up with getaddrinfo on Android, but only with a C compiler
// (net/cgo_stub.go, go.dev/issue/10714). Otherwise it asks the servers of
// /etc/resolv.conf, which Android does not have, and then 127.0.0.1. Asking
// the network's servers directly would need the Activity to follow them, and
// would leave out Private DNS, the names of a VPN and the system's cache. So
// Go's resolver makes the queries and reads the answers, of any type, and the
// system's resolver carries them (android_res_nsend of <android/multinetwork.h>,
// since Android 10). It chooses the network itself, for each query.
//
// An error still names the server that Go would have asked: "lookup x on
// 127.0.0.1:53". A net.Resolver that an app makes itself is not this one.

//cgo:func aResNSend C.android_res_nsend "libandroid.so"
//cgo:func aResNResult C.android_res_nresult "libandroid.so"
//cgo:func aResCancel C.android_res_cancel "libandroid.so"

func aResNSend(network uint64, msg unsafe.Pointer, length uintptr, flags uint32) int32
func aResNResult(fd int32, rcode, answer unsafe.Pointer, length uintptr) int32
func aResCancel(fd int32)

func init() {
	net.DefaultResolver.PreferGo = true
	net.DefaultResolver.Dial = func(context.Context, string, string) (net.Conn, error) {
		return &dnsConn{ask: resolve}, nil
	}
	// The authorities that the system trusts are updated apart from it since
	// Android 14, in a module; crypto/x509 knows only the folder of before.
	const roots = "/apex/com.android.conscrypt/cacerts"
	if _, err := os.Stat(roots); err == nil && os.Getenv("SSL_CERT_DIR") == "" {
		_ = os.Setenv("SSL_CERT_DIR", roots)
	}
}

// resolve gives a DNS query to the system and waits for the answer.
func resolve(query []byte, until time.Time) ([]byte, error) {
	const unspecified = 0 // NETWORK_UNSPECIFIED: the app's network of now
	fd := aResNSend(unspecified, unsafe.Pointer(&query[0]), uintptr(len(query)), 0)
	if fd < 0 {
		return nil, os.NewSyscallError("android_res_nsend", unix.Errno(-fd))
	}
	for {
		wait := -1
		if !until.IsZero() {
			wait = int(max(time.Until(until), 0)/time.Millisecond) + 1
		}
		n, err := unix.Poll([]unix.PollFd{{Fd: fd, Events: unix.POLLIN}}, wait)
		switch {
		case err == unix.EINTR:
			continue
		case err != nil:
			aResCancel(fd)
			return nil, os.NewSyscallError("poll", err)
		case n == 0:
			aResCancel(fd)
			return nil, os.ErrDeadlineExceeded
		}
		break
	}
	answer := make([]byte, 8<<10) // MAXPACKET of the system's resolver
	rcode := new(int32)           // which the answer has too
	// It closes fd.
	n := aResNResult(fd, unsafe.Pointer(rcode), unsafe.Pointer(&answer[0]), uintptr(len(answer)))
	if n == -int32(unix.ESRCH) {
		// "No such process": the app has no network.
		n = -int32(unix.ENETDOWN)
	}
	if n < 0 {
		return nil, os.NewSyscallError("android_res_nresult", unix.Errno(-n))
	}
	return answer[:n], nil
}
