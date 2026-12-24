package core

import "github.com/kuronosu/tela/internal/platform"

// awake is what keeps the screen of an app's user on (KeepAwake).
type awake struct{ holders int }

type awakeKey struct{}

// KeepAwake keeps the screen on until release is called, for any number of
// callers at once (platform.AwakeDesktop). The error is the system's, which
// wraps platform.ErrUnsupported where there is no such service; release does
// nothing then, nor the second time. UI thread.
func (d Desktop) KeepAwake() (release func(), err error) {
	svc, ok := d.Services().(platform.AwakeDesktop)
	if !ok {
		return func() {}, platform.ErrUnsupported
	}
	a := d.Local(awakeKey{}, func() any { return &awake{} }).(*awake)
	if a.holders == 0 {
		if err := svc.KeepAwake(true, ""); err != nil {
			return func() {}, err
		}
	}
	a.holders++
	held := true
	return func() {
		if !held {
			return
		}
		held = false
		if a.holders--; a.holders == 0 && !d.Ended() {
			_ = svc.KeepAwake(false, "")
		}
	}, nil
}
