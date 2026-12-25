package auto

import (
	"github.com/kuronosu/tela/internal/platform"
	"github.com/kuronosu/tela/internal/platform/web"
)

func named(name string) (platform.Backend, error) {
	return nil, errUnknown(name, []string{"web"})
}
func newHeadless() (platform.Backend, error) { return named("headless") }
func native() (platform.Backend, error)      { return web.New() }
func prefetch(string)                        {}
func dropPrefetch()                          {}
