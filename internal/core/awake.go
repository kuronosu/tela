package core

import (
	"slices"

	"github.com/kuronosu/tela/internal/platform"
)

// awake is what keeps the screen of an app's user on (KeepAwake).
type awake struct{ holders []*awakeHolder }

type awakeHolder struct{ failed func(error) }

type awakeKey struct{}

// KeepAwake keeps the screen on until release is called, for any number of
// callers at once (platform.AwakeDesktop). The error is the system's, which
// wraps platform.ErrUnsupported where there is no such service; release does
// nothing then, nor the second time. A system that answers later calls failed,
// if it is not nil, on the UI thread, unless release was called. UI thread.
func (d Desktop) KeepAwake(failed func(error)) (release func(), err error) {
	svc, ok := d.Services().(platform.AwakeDesktop)
	if !ok {
		return func() {}, platform.ErrUnsupported
	}
	a := d.Local(awakeKey{}, func() any { return &awake{} }).(*awake)
	if len(a.holders) == 0 {
		if err := svc.KeepAwake(true, "", a.fail); err != nil {
			return func() {}, err
		}
	}
	h := &awakeHolder{failed}
	a.holders = append(a.holders, h)
	return func() {
		i := slices.Index(a.holders, h)
		if i < 0 {
			return
		}
		a.holders = slices.Delete(a.holders, i, i+1)
		if len(a.holders) == 0 && !d.Ended() {
			_ = svc.KeepAwake(false, "", nil)
		}
	}, nil
}

// fail tells the callers that the screen is not kept on. The next one asks the
// system again.
func (a *awake) fail(err error) {
	lost := a.holders
	a.holders = nil
	for _, h := range lost {
		if h.failed != nil {
			h.failed(err)
		}
	}
}
