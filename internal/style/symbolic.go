package style

import (
	"strconv"
	"strings"
	"sync"

	"github.com/kuronosu/tela/internal/gfx"
)

// Symbolic styles (ADR-352): Compute with lengths and theme tokens that keep
// their names, for a style that is written as CSS instead of painted
// (internal/webhtml). p-4 is then "1rem" and not 16 pixels, and bg-primary
// the token and not its color, so one computed style serves every root font
// size, viewport and color scheme.
//
// A symbolic length is a number that stands for a text: the ops copy lengths
// but do not calculate with them (the few that do evaluate them as numbers:
// env.px), so the number that arrives in the style is the one that went in.
// Nothing of this file is linked into a program that does not call it.

// Symbols are the texts of the symbolic lengths. The zero value is ready;
// its methods may be called from any goroutine.
type Symbols struct {
	mu    sync.RWMutex
	texts []string
	index map[string]float32
}

// firstSymbol is the number of the first symbolic length: from here to twice
// its value every whole number is a float32, and no real length is as large.
const firstSymbol = 1 << 23

// Name returns the number that stands for the CSS length text.
func (y *Symbols) Name(text string) float32 {
	y.mu.RLock()
	v, ok := y.index[text]
	y.mu.RUnlock()
	if ok {
		return v
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	if v, ok := y.index[text]; ok {
		return v
	}
	if y.index == nil {
		y.index = map[string]float32{}
	}
	if len(y.texts) >= firstSymbol {
		return 0
	}
	v = float32(firstSymbol + len(y.texts))
	y.texts = append(y.texts, text)
	y.index[text] = v
	return v
}

// Text returns the text that px stands for, and whether it is a symbolic
// length; a negative one is the text times -1.
func (y *Symbols) Text(px float32) (text string, ok bool) {
	neg := px < 0
	if neg {
		px = -px
	}
	if !(px >= firstSymbol && px < 2*firstSymbol) {
		return "", false
	}
	y.mu.RLock()
	defer y.mu.RUnlock()
	i := int(px) - firstSymbol
	if i >= len(y.texts) {
		return "", false
	}
	if neg {
		return "-1 * (" + y.texts[i] + ")", true
	}
	return y.texts[i], true
}

// Compute is Compute with symbolic lengths. The colors of the tokens are
// those of cx.Theme.
func (y *Symbols) Compute(cx *Context, in Input) *ComputedStyle {
	c := *cx
	c.sym = y.eval
	return Compute(&c, in)
}

// eval evaluates x: with its percentage apart, as Compute keeps it, or
// whole, in the text.
func (y *Symbols) eval(x lenExpr, whole bool) LP {
	if x.fn == nil && x.rem == 0 && x.em == 0 && x.ch == 0 && x.vw == 0 && x.vh == 0 && (!whole || x.pct == 0) {
		return LP{Px: x.px, Pct: x.pct}
	}
	s, pct := x.css(whole)
	return LP{Px: y.Name(s), Pct: pct}
}

// css writes the expression as the inside of a calc(), and returns the
// percentage that is not in the text (whole false).
func (x *lenExpr) css(whole bool) (s string, pct float32) {
	if f := x.fn; f != nil {
		args, pcts := make([]string, len(f.args)), make([]float32, len(f.args))
		for i := range f.args {
			args[i], pcts[i] = f.args[i].css(whole)
		}
		switch f.kind { // the arguments of the first three have no percentage
		case fnMin:
			return "min(" + strings.Join(args, ", ") + ")", 0
		case fnMax:
			return "max(" + strings.Join(args, ", ") + ")", 0
		case fnClamp:
			return "clamp(" + strings.Join(args, ", ") + ")", 0
		case fnSum:
			return args[0] + " + " + args[1], pcts[0] + pcts[1]
		case fnSafe:
			return safeCSS(int(f.args[0].px)), 0
		}
		k := f.args[1].px // fnScale
		return "(" + args[0] + ") * " + cssNumber(k), float32(pcts[0] * k)
	}
	var terms []string
	add := func(v float32, unit string) {
		if v != 0 {
			terms = append(terms, cssNumber(v)+unit)
		}
	}
	if whole {
		add(x.pct, "%")
	} else {
		pct = x.pct
	}
	add(x.px, "px")
	add(x.rem, "rem")
	add(x.em, "em")
	add(float32(x.ch*ChPerEm), "em") // as eval has it, whatever the font's 0
	add(x.vw, "vw")
	add(x.vh, "svh") // Tela's window is what a phone shows with its bars
	if len(terms) == 0 {
		return "0px", pct
	}
	return strings.Join(terms, " + "), pct
}

func cssNumber(v float32) string {
	// Six digits: what is behind them is float32 noise (0.1rem * 3).
	s := strconv.FormatFloat(float64(v), 'g', 6, 32)
	if strings.Contains(s, "e") {
		s = strconv.FormatFloat(float64(v), 'f', 6, 32)
	}
	return s
}

// SymbolicTheme returns a copy of th whose tokens are the colors that color
// gives for their names, in both color schemes.
func SymbolicTheme(th *Theme, color func(token string) gfx.Color) *Theme {
	c := *th
	c.Tokens = make(map[string]SchemeColor, len(th.Tokens))
	for _, name := range th.TokenNames() {
		v := color(name)
		c.Tokens[name] = SchemeColor{Light: v, Dark: v}
	}
	return &c
}

// UsesViewport reports whether the class name (without its variants) has a
// style that Compute picks by the width of the viewport itself.
func UsesViewport(class string) bool { return class == "container" }

// Styles reports whether a rule of c, whatever its condition, belongs to a
// utility whose name starts with prefix: outline-none for "outline".
func (c *Classes) Styles(prefix string) bool {
	for i := range c.Rules {
		name := c.Rules[i].Class
		name = strings.TrimPrefix(name[lastVariant(name):], "-")
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// lastVariant returns where the utility starts in a class: after the last
// colon outside of brackets.
func lastVariant(class string) int {
	depth, at := 0, 0
	for i := 0; i < len(class); i++ {
		switch class[i] {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case ':':
			if depth == 0 {
				at = i + 1
			}
		}
	}
	return at
}

// Lines returns the style of a child of a parent with the divide d
// that has no border of its own, for a text direction: the lines.
func (d *Divide) Lines(cx *Context, dir Dir) *ComputedStyle {
	return Compute(cx, Input{Kind: KindDiv, Parent: &ComputedStyle{Divide: d, Opacity: 1}, Dir: dir})
}

// UnsetDivide is a divide that no class gives: a child of it whose borders
// are still these has set none.
func UnsetDivide() *Divide {
	ax := divideAxis{set: true, width: -1}
	return &Divide{x: ax, y: ax, style: 255, hasStyle: true, color: solidSpec(gfx.Color{R: -2, G: -2, B: -2, A: 1})}
}
