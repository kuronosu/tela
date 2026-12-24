package headless

import (
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

var _ platform.ShareDesktop = desktop{}

// Share records a share sheet, a Dialog of kind DialogShare that waits for
// AnswerDialog (DialogResponse.Shared). ServiceShare makes it unsupported.
func (d desktop) Share(s platform.Share, done func(bool, error)) error {
	if done == nil {
		panic("headless: Share called with a nil callback")
	}
	if err := platform.CheckShare(s); err != nil {
		return err
	}
	s.Files = slices.Clone(s.Files)
	return d.request(Dialog{Kind: DialogShare, Share: s}, ServiceShare, func(r DialogResponse) {
		done(r.Shared && r.Err == nil, r.Err)
	})
}
