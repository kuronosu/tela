package platform

// NetworkDesktop is a [Desktop] that knows whether the computer has a network
// (contract v22, ADR-370). It is optional: without it the app takes it that there
// is one, and learns otherwise when a request fails.
//
// The web backend has navigator.onLine, and Linux the portal's NetworkMonitor
// (GetAvailable, changed), else NetworkManager's State, and macOS
// SCNetworkReachability of 0.0.0.0 (ADR-375). Windows has the routes of
// the IP Helper API (GetBestInterfaceEx, NotifyRouteChange2), iOS
// nw_path_monitor, and Android the default network of ConnectivityManager.
type NetworkDesktop interface {
	// Online reports whether there is a network, which may not reach the
	// internet, nor the app's server. It does not wait for a system that is
	// slow to answer: it is true until the answer, which WatchNetwork then
	// tells if it is false. UI thread.
	Online() bool
	// WatchNetwork calls f, on the UI thread, when that changes, until stop is
	// called. UI thread.
	WatchNetwork(f func(online bool)) (stop func())
}
