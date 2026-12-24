package cocoa

// SCNetworkReachabilityFlags (SCNetworkReachability.h).
const (
	reachable            = uint32(1 << 1)
	connectionRequired   = uint32(1 << 2)
	connectionOnTraffic  = uint32(1 << 3)
	interventionRequired = uint32(1 << 4)
	connectionOnDemand   = uint32(1 << 5)
)

// onlineFlags reports whether the flags of 0.0.0.0 say that there is a network,
// as Apple's Reachability sample reads them: there is a route, and a connection
// that has to be made for it (a VPN on demand) is made without the user.
func onlineFlags(flags uint32) bool {
	switch {
	case flags&reachable == 0:
		return false
	case flags&connectionRequired == 0:
		return true
	}
	return flags&(connectionOnDemand|connectionOnTraffic) != 0 && flags&interventionRequired == 0
}
