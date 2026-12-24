package platform

// NetworkDesktop is a [Desktop] that knows whether the computer has a network
// (contract v22, ADR-370). It is optional: without it the app takes it that there
// is one, and learns otherwise when a request fails.
//
// The web backend has navigator.onLine. Linux has the portal's NetworkMonitor
// (GetAvailable, changed) and NetworkManager's Connectivity, Windows
// INetworkListManager (IsConnected, and its events) and macOS an NWPathMonitor or
// SCNetworkReachability.
type NetworkDesktop interface {
	// Online reports whether there is a network, which may not reach the
	// internet, nor the app's server. UI thread.
	Online() bool
	// WatchNetwork calls f, on the UI thread, when that changes, until stop is
	// called. UI thread.
	WatchNetwork(f func(online bool)) (stop func())
}
