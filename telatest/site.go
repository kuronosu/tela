package telatest

import (
	"encoding/json"
	"slices"

	"github.com/kuronosu/tela"
	"github.com/kuronosu/tela/internal/core"
	"github.com/kuronosu/tela/internal/stdfonts"
	"github.com/kuronosu/tela/internal/webhtml"
)

// SiteKind says what the pages of [SiteJSON] are for.
type SiteKind int

const (
	// SiteAuto is a site without a program if the app needs none, and the
	// first paint of its program otherwise.
	SiteAuto = SiteKind(webhtml.SiteAuto)
	// SiteStatic is a site without a program. Its pages have what
	// tela.UseAsync loads, waited for up to [Timeout].
	SiteStatic = SiteKind(webhtml.SiteStatic)
	// SiteProgram is the first paint of the app's program.
	SiteProgram = SiteKind(webhtml.SiteProgram)
)

// SiteJSON renders root as the HTML pages of a site, one for each path of
// its router.Routes without parameters and each that a Route.Prerender lists,
// and returns them with their
// stylesheets, images and fonts as the JSON that tela build -web reads.
// Hooks have their first values and no effect runs. The options
// are those of the other headless functions; [FromApp] gives the app's fonts,
// theme and root class. [Size] and [Dark] change nothing: a page adapts to
// the browser's window.
func SiteJSON(root tela.Component, kind SiteKind, opts ...Option) (js []byte, err error) {
	// Those of tela.FontURL are for the browser alone: the pages name them.
	var fonts []core.Font
	cfg, _, err := headlessSetup(root, append(slices.Clone(opts), func(c *config) {
		fonts = c.coreFonts()
		c.fonts = slices.DeleteFunc(slices.Clone(c.fonts), func(f tela.Font) bool {
			_, _, ok := core.Font(f).Fetched()
			return ok
		})
	}))
	if err != nil {
		return nil, err
	}
	node, err := rootOf(root)
	if err != nil {
		return nil, err
	}
	defer recovered(&err)
	site, err := webhtml.RenderSite(core.Node(node), webhtml.Options{Config: cfg.coreConfig(), Fonts: fonts, Defaults: stdfonts.Sources(), Wait: cfg.timeout}, webhtml.SiteKind(kind))
	if err != nil {
		return nil, err
	}
	return json.Marshal(site)
}
