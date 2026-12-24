//go:build darwin

package darwin

import (
	"structs"
	"sync"
)

// SystemConfiguration's network reachability (SCNetworkReachability.h, macOS
// 10.3; deprecated since 14.4 in favor of the Network framework, and there).
// Opened on first use.

const frameworkSystemConfiguration = "/System/Library/Frameworks/SystemConfiguration.framework/SystemConfiguration"

// SCNetworkReachabilityContext is the context of a callback, which
// SCNetworkReachabilitySetCallback copies. The functions may be 0.
type SCNetworkReachabilityContext struct {
	_               structs.HostLayout
	Version         int
	Info            uintptr
	Retain          uintptr
	Release         uintptr
	CopyDescription uintptr
}

// SCNetworkReachability functions, bound by LoadSystemConfiguration. The
// callback is a void (*)(SCNetworkReachabilityRef, uint32_t flags, void *info).
var (
	SCNetworkReachabilityGetFlags              func(target uintptr, flags *uint32) bool
	SCNetworkReachabilitySetCallback           func(target, callback uintptr, context *SCNetworkReachabilityContext) bool
	SCNetworkReachabilityScheduleWithRunLoop   func(target, runLoop, mode uintptr) bool
	SCNetworkReachabilityUnscheduleFromRunLoop func(target, runLoop, mode uintptr) bool
	scNetworkReachabilityCreateWithAddress     func(allocator uintptr, address *sockaddrIn) uintptr
	systemConfigurationOnce                    sync.Once
	systemConfigurationErr                     error
)

// sockaddrIn is netinet/in.h's struct sockaddr_in.
type sockaddrIn struct {
	_              structs.HostLayout
	length, family uint8
	port           uint16
	addr           uint32
	zero           [8]uint8
}

// LoadSystemConfiguration opens the framework and binds the functions, once.
func LoadSystemConfiguration() error {
	systemConfigurationOnce.Do(func() {
		systemConfigurationErr = loadOptional(frameworkSystemConfiguration, func(lib uintptr) {
			bind(&SCNetworkReachabilityGetFlags, lib, "SCNetworkReachabilityGetFlags")
			bind(&SCNetworkReachabilitySetCallback, lib, "SCNetworkReachabilitySetCallback")
			bind(&SCNetworkReachabilityScheduleWithRunLoop, lib, "SCNetworkReachabilityScheduleWithRunLoop")
			bind(&SCNetworkReachabilityUnscheduleFromRunLoop, lib, "SCNetworkReachabilityUnscheduleFromRunLoop")
			bind(&scNetworkReachabilityCreateWithAddress, lib, "SCNetworkReachabilityCreateWithAddress")
		})
	})
	return systemConfigurationErr
}

// SCNetworkReachabilityCreate returns the reachability of 0.0.0.0 (+1: CFRelease
// it), which stands for the network in general, IPv4 and IPv6 (the README of
// Apple's Reachability sample). After LoadSystemConfiguration.
func SCNetworkReachabilityCreate() uintptr {
	const afINET = 2
	return scNetworkReachabilityCreateWithAddress(0, &sockaddrIn{length: 16, family: afINET})
}
