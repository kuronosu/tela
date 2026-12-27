package platform

// BadgeDesktop is a [Desktop] that shows a number on the app's icon (contract
// v22, ADR-370). It is optional: a Desktop that does not implement it shows none,
// and one that does may answer [ErrUnsupported] still.
//
// The web backend has navigator.setAppBadge, macOS NSDockTile's badgeLabel, and
// Linux the signal com.canonical.Unity.LauncherEntry.Update for the app's desktop
// entry, which KDE's task manager and docks show and GNOME does not (ADR-375).
// Windows has ITaskbarList3::SetOverlayIcon, a picture of the number for each
// window; the BadgeUpdateManager of a packaged app is not used. iOS has the
// notification center's setBadgeCount, and Android nothing.
type BadgeDesktop interface {
	// SetBadge shows n on the icon of app, and nothing for 0. n is not
	// negative. It is nil where nobody can tell whether the number is seen.
	// UI thread.
	SetBadge(app HandlerApp, n int) error
}

// CheckBadge panics if n cannot be a badge.
func CheckBadge(n int) {
	if n < 0 {
		panicf("platform: SetBadge(%d): the number on an icon is not negative; 0 takes it away", n)
	}
}
