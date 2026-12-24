package cocoa

import "testing"

func TestOnlineFlags(t *testing.T) {
	for _, c := range []struct {
		flags uint32
		want  bool
	}{
		{0, false},
		{reachable, true},
		{reachable | 1<<17, true}, // kSCNetworkReachabilityFlagsIsDirect
		{connectionRequired, false},
		{reachable | connectionRequired, false},
		{reachable | connectionRequired | connectionOnTraffic, true},
		{reachable | connectionRequired | connectionOnDemand, true},
		{reachable | connectionRequired | connectionOnTraffic | interventionRequired, false},
	} {
		if got := onlineFlags(c.flags); got != c.want {
			t.Errorf("onlineFlags(%#x) = %t, want %t", c.flags, got, c.want)
		}
	}
}
