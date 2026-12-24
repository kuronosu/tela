//go:build darwin

package cocoa

import (
	"fmt"

	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.AwakeDesktop = desktop{}

// KeepAwake: see platform.AwakeDesktop. It is a power assertion of IOKit
// (ADR-375), as browsers and players make. macOS answers at once, so failed is
// never called. A lid that closes, the Apple menu or a low battery still put the
// computer to sleep.
func (d desktop) KeepAwake(on bool, reason string, _ func(error)) error {
	desk := &d.b.desk
	switch {
	case on == (desk.awakeEnd != nil):
		return nil
	case !on:
		desk.awakeEnd()
		return nil
	case d.b.closed:
		return errClosed
	}
	if err := darwin.LoadIOKit(); err != nil {
		return fmt.Errorf("cocoa: KeepAwake: %w: %w", err, platform.ErrUnsupported)
	}
	if reason == "" {
		reason = d.b.menus.strings.Get(platform.StringAwakeReason, "The app keeps the screen on")
	}
	pool := darwin.PoolPush()
	defer darwin.PoolPop(pool)
	id, status := darwin.IOPMAssertionCreate(darwin.IOPMAssertPreventUserIdleDisplaySleep, awakeReason(reason))
	if status != 0 {
		return fmt.Errorf("cocoa: KeepAwake: IOPMAssertionCreateWithName failed (IOReturn %#x): %w", uint32(status), platform.ErrUnsupported)
	}
	desk.awakeEnd = func() {
		desk.awakeEnd = nil
		darwin.IOPMAssertionRelease(id)
	}
	return nil
}
