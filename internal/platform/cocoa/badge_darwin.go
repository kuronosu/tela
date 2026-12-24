//go:build darwin

package cocoa

import (
	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.BadgeDesktop = desktop{}

// SetBadge: see platform.BadgeDesktop. It is the label of the app's Dock tile
// (NSDockTile, ADR-375), which goes when the process ends. The user may hide the
// badges of an app that sends notifications, in System Settings, and macOS does
// not tell.
func (d desktop) SetBadge(who platform.HandlerApp, n int) error {
	platform.CheckHandlerApp("SetBadge", who, false)
	platform.CheckBadge(n)
	if d.b.closed {
		return errClosed
	}
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	label := darwin.ID(0) // nil: no badge
	if n > 0 {
		label = darwin.AutoString(badgeLabel(n))
	}
	darwin.Send(dockTile(), darwin.Sel("setBadgeLabel:"), label)
	return nil
}

func dockTile() darwin.ID { return darwin.Send(app.ns, darwin.Sel("dockTile")) }
