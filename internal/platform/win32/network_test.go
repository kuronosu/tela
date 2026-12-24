package win32

import (
	"syscall"
	"testing"
)

func TestRoutesOnline(t *testing.T) {
	const ok, notSupported = syscall.Errno(0), syscall.Errno(50)
	for _, tc := range []struct {
		v4, v6 syscall.Errno
		want   bool
	}{
		{ok, ok, true},
		{ok, errNetworkUnreachable, true},
		{errNetworkUnreachable, ok, true},
		{errNetworkUnreachable, errNetworkUnreachable, false},
		{errHostUnreachable, errNotFound, false},
		{errNetworkUnreachable, notSupported, false}, // no IPv6
		{notSupported, errNetworkUnreachable, true},  // it cannot tell
		{notSupported, notSupported, true},
	} {
		if got := routesOnline(tc.v4, tc.v6); got != tc.want {
			t.Errorf("routesOnline(%d, %d) = %v, want %v", tc.v4, tc.v6, got, tc.want)
		}
	}
}
