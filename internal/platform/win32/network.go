package win32

import "syscall"

// What GetBestInterfaceEx answers when no route leads to an address
// (winerror.h).
const (
	errNotFound           = syscall.Errno(1168)
	errNetworkUnreachable = syscall.Errno(1231)
	errHostUnreachable    = syscall.Errno(1232)
)

// routesOnline reports whether there is a network, from what GetBestInterfaceEx
// answered for an address of the internet by IPv4 and by IPv6. Where it cannot
// tell, there is.
func routesOnline(v4, v6 syscall.Errno) bool {
	none := func(e syscall.Errno) bool {
		return e == errNotFound || e == errNetworkUnreachable || e == errHostUnreachable
	}
	return v6 == 0 || !none(v4)
}
