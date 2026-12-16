package gfx

import (
	"fmt"
	"math"
)

// FilterGraph is an SVG filter element (Filter Effects Module Level 1): a
// filter region and a list of primitives, each of which reads the source
// (the layer's pixels) or the results of earlier primitives. It is a Filter
// of PushLayer (ADR-322); BackdropFilter does not take it.
//
// Everything is in the local space of the PushLayer (SVG's user space):
// Region, the primitives' subregions, offsets, standard deviations, light
// positions. The source is the layer's content clipped to Region, the
// result is the last primitive's, transparent outside Region and outside
// the primitive's subregion. A rasterizer evaluates the graph in a space
// whose axes are those of the local space scaled to device pixels (under a
// rotation or a skew, the layer is rendered without them and the result is
// drawn with them, as resvg and Chromium do), at device resolution unless
// the region would exceed its limits, where it lowers the resolution.
//
// A FilterGraph is used by pointer and must not be changed once a Builder
// has recorded it: display lists share it, and gfx.Equal compares graphs
// by identity. A layer whose filters include a FilterGraph holds only
// FilterGraphs (several apply in order, each to the previous one's
// result); the Builder panics otherwise.
type FilterGraph struct {
	// Region is the filter region. A graph with an empty region shows
	// nothing.
	Region Rect
	// Prims are the primitives in document order. A graph without
	// primitives makes the layer transparent.
	Prims []FilterPrim
}

func (*FilterGraph) isFilter() {}

// FilterInput is an input of a filter primitive: SourceGraphic,
// SourceAlpha, or k >= 0, the result of Prims[k] (an earlier primitive).
type FilterInput int32

const (
	// SourceGraphic is the layer's content.
	SourceGraphic FilterInput = -1
	// SourceAlpha is the layer content's alpha, with black color.
	SourceAlpha FilterInput = -2
)

// FilterPrim is one primitive of a FilterGraph.
type FilterPrim struct {
	// Op is the operation (FeBlend, FeGaussianBlur, ...).
	Op FilterOp
	// In are the inputs in the order the operation takes them: in and in2
	// (FeBlend, FeComposite, FeDisplacementMap), the nodes of FeMerge,
	// none for FeFlood, FeImage and FeTurbulence, in otherwise. An
	// operation given the wrong number of inputs is transparent.
	In []FilterInput
	// Subregion is the primitive subregion, resolved: the result is
	// transparent outside it (and outside the filter region).
	Subregion Rect
	// LinearRGB: the primitive operates on linearRGB values
	// (color-interpolation-filters: linearRGB, SVG's initial value);
	// otherwise on sRGB values. FeOffset, FeTile and FeDisplacementMap keep
	// the color space of their input, FeFlood and FeImage give sRGB.
	LinearRGB bool
}

// FilterOp is the operation of a filter primitive. The interface is
// sealed: the Fe* types of this package are its implementations.
type FilterOp interface{ isFilterOp() }

func (FeBlend) isFilterOp()             {}
func (FeColorMatrix) isFilterOp()       {}
func (FeComponentTransfer) isFilterOp() {}
func (FeComposite) isFilterOp()         {}
func (FeConvolveMatrix) isFilterOp()    {}
func (FeLighting) isFilterOp()          {}
func (FeDisplacementMap) isFilterOp()   {}
func (FeDropShadow) isFilterOp()        {}
func (FeFlood) isFilterOp()             {}
func (FeGaussianBlur) isFilterOp()      {}
func (FeImage) isFilterOp()             {}
func (FeMerge) isFilterOp()             {}
func (FeMorphology) isFilterOp()        {}
func (FeOffset) isFilterOp()            {}
func (FeTile) isFilterOp()              {}
func (FeTurbulence) isFilterOp()        {}

// FeBlend blends In[0] (the source) onto In[1] (the backdrop) with Mode, one
// of the W3C modes (SrcOver to Luminosity; PlusLighter counts as SrcOver,
// as in usvg).
type FeBlend struct{ Mode BlendMode }

// FeColorMatrix applies a 4x5 matrix to the unpremultiplied colors, like
// ColorMatrix (feColorMatrix's saturate, hueRotate and luminanceToAlpha are
// matrices too). Results are clamped to [0, 1].
type FeColorMatrix struct{ M [20]float32 }

// TransferKind is the type of a FeComponentTransfer function.
type TransferKind uint8

const (
	TransferIdentity TransferKind = iota
	TransferTable
	TransferDiscrete
	TransferLinear
	TransferGamma
)

// TransferFunc is one channel's function of FeComponentTransfer (feFuncR,
// feFuncG, feFuncB, feFuncA) on unpremultiplied values in [0, 1].
type TransferFunc struct {
	Kind TransferKind
	// Values is tableValues (TransferTable, TransferDiscrete); an empty
	// table is the identity.
	Values                      []float32
	Slope, Intercept            float32 // TransferLinear
	Amplitude, Exponent, Offset float32 // TransferGamma
}

// FeComponentTransfer remaps the unpremultiplied channels R, G, B and A.
type FeComponentTransfer struct{ Funcs [4]TransferFunc }

// CompositeOp is the operator of FeComposite.
type CompositeOp uint8

const (
	CompositeOver CompositeOp = iota
	CompositeIn
	CompositeOut
	CompositeAtop
	CompositeXor
	CompositeLighter
	CompositeArithmetic
)

// FeComposite composites In[0] onto In[1] with Op; CompositeArithmetic
// computes K[0]·i1·i2 + K[1]·i1 + K[2]·i2 + K[3] on premultiplied values,
// clamped.
type FeComposite struct {
	Op CompositeOp
	K  [4]float32
}

// EdgeMode extends the input of FeConvolveMatrix beyond its edges.
type EdgeMode uint8

const (
	EdgeDuplicate EdgeMode = iota
	EdgeWrap
	EdgeMirror
	EdgeNone
)

// FeConvolveMatrix convolves In[0] with Kernel (OrderX x OrderY weights in
// row-major order, as written: the rasterizer rotates it by 180 degrees as
// feConvolveMatrix asks), divided by Divisor, plus Bias, in device pixels.
// Target is the kernel cell over the pixel computed. An invalid kernel (a
// length other than OrderX·OrderY, a target outside it) makes the
// primitive a copy of its input.
type FeConvolveMatrix struct {
	OrderX, OrderY   int
	Kernel           []float32
	Divisor, Bias    float32
	TargetX, TargetY int
	Edge             EdgeMode
	PreserveAlpha    bool
}

// LightKind is the kind of a light source.
type LightKind uint8

const (
	LightDistant LightKind = iota
	LightPoint
	LightSpot
)

// LightSource is the light of FeLighting: feDistantLight (Azimuth,
// Elevation in degrees), fePointLight (X, Y, Z), feSpotLight (X, Y, Z,
// PointsAt, SpecularExponent, LimitingConeAngle in degrees when HasCone).
// Positions are in the local space; Z is in local units too.
type LightSource struct {
	Kind                            LightKind
	Azimuth, Elevation              float32
	X, Y, Z                         float32
	PointsAtX, PointsAtY, PointsAtZ float32
	SpecularExponent                float32
	LimitingConeAngle               float32
	HasCone                         bool
}

// FeLighting is feDiffuseLighting or, with Specular, feSpecularLighting: the
// alpha of In[0] is a height map lit by Light in Color.
type FeLighting struct {
	Specular     bool
	SurfaceScale float32
	Constant     float32 // diffuseConstant or specularConstant
	Exponent     float32 // specularExponent
	Color        Color
	Light        LightSource
}

// FeDisplacementMap moves the pixels of In[0] by the channels XChannel and
// YChannel (0 R, 1 G, 2 B, 3 A) of In[1], times Scale.
type FeDisplacementMap struct {
	Scale              float32
	XChannel, YChannel uint8
}

// FeDropShadow is In[0] over its alpha blurred, offset and tinted.
type FeDropShadow struct {
	DX, DY           float32
	StdDevX, StdDevY float32
	Color            Color
}

// FeFlood fills the subregion with Color.
type FeFlood struct{ Color Color }

// FeGaussianBlur blurs In[0]; a standard deviation of 0 or less leaves that
// axis unblurred.
type FeGaussianBlur struct{ StdDevX, StdDevY float32 }

// FeImage renders List, in the local space, into the subregion (clipped to
// it). A reference to an element is the element's commands; an image file
// is a DrawImage. A nil List is transparent.
type FeImage struct{ List *DisplayList }

// FeMerge stacks its inputs with source-over, the first at the bottom.
type FeMerge struct{}

// FeMorphology erodes (or with Dilate, dilates) In[0] with radii RX, RY; a
// radius that is not positive makes the primitive a copy of its input.
type FeMorphology struct {
	Dilate bool
	RX, RY float32
}

// FeOffset moves In[0] by DX, DY (rounded to whole device pixels).
type FeOffset struct{ DX, DY float32 }

// FeTile repeats the subregion of its input over its own subregion.
type FeTile struct{}

// FeTurbulence is Perlin noise (SVG 1.1's reference code). Octaves beyond
// a few tens change nothing visible; the rasterizer caps them.
type FeTurbulence struct {
	BaseFreqX, BaseFreqY float32
	Octaves              int
	Seed                 float32
	Stitch, Fractal      bool
}

// IsGraph reports whether fs, the filters of a layer, are filter graphs: a
// recorded layer whose filters include one holds only graphs.
func IsGraph(fs []Filter) bool {
	for _, f := range fs {
		if _, ok := f.(*FilterGraph); ok {
			return true
		}
	}
	return false
}

// GraphBounds returns the union of the regions of the FilterGraphs of fs,
// and whether fs holds any.
func GraphBounds(fs []Filter) (Rect, bool) {
	var u Rect
	any := false
	for _, f := range fs {
		if g, ok := f.(*FilterGraph); ok {
			if !any {
				u, any = g.Region, true
			} else {
				u = u.Union(g.Region)
			}
		}
	}
	return u, any
}

// valid reports whether every value of g is finite and every input refers
// to an earlier primitive.
func (g *FilterGraph) valid() bool {
	if g == nil || !g.Region.IsFinite() {
		return false
	}
	for i := range g.Prims {
		p := &g.Prims[i]
		if p.Op == nil || !p.Subregion.IsFinite() {
			return false
		}
		for _, in := range p.In {
			if in < SourceAlpha || int(in) >= i {
				return false
			}
		}
		if !opFinite(p.Op) {
			return false
		}
	}
	return true
}

func allFinite(vs ...float32) bool {
	for _, v := range vs {
		if !finite(v) {
			return false
		}
	}
	return true
}

func opFinite(op FilterOp) bool {
	switch o := op.(type) {
	case FeBlend:
		return o.Mode <= Luminosity || o.Mode == PlusLighter
	case FeColorMatrix:
		return allFinite(o.M[:]...)
	case FeComponentTransfer:
		for _, f := range o.Funcs {
			if !allFinite(f.Values...) || !allFinite(f.Slope, f.Intercept, f.Amplitude, f.Exponent, f.Offset) {
				return false
			}
		}
		return true
	case FeComposite:
		return o.Op <= CompositeArithmetic && allFinite(o.K[:]...)
	case FeConvolveMatrix:
		return allFinite(o.Kernel...) && allFinite(o.Divisor, o.Bias) && o.Edge <= EdgeNone
	case FeLighting:
		l := o.Light
		return o.Color.IsFinite() && allFinite(o.SurfaceScale, o.Constant, o.Exponent, l.Azimuth, l.Elevation,
			l.X, l.Y, l.Z, l.PointsAtX, l.PointsAtY, l.PointsAtZ, l.SpecularExponent, l.LimitingConeAngle) &&
			l.Kind <= LightSpot
	case FeDisplacementMap:
		return finite(o.Scale) && o.XChannel < 4 && o.YChannel < 4
	case FeDropShadow:
		return allFinite(o.DX, o.DY, o.StdDevX, o.StdDevY) && o.Color.IsFinite()
	case FeFlood:
		return o.Color.IsFinite()
	case FeGaussianBlur:
		return allFinite(o.StdDevX, o.StdDevY)
	case FeMorphology:
		return allFinite(o.RX, o.RY)
	case FeOffset:
		return allFinite(o.DX, o.DY)
	case FeTurbulence:
		return allFinite(o.BaseFreqX, o.BaseFreqY, o.Seed)
	case FeImage, FeMerge, FeTile:
		return true
	}
	return false
}

// graphFilters checks the filters of a layer that holds a FilterGraph: they
// must all be graphs (a programmer error otherwise), and valid (ok false
// otherwise).
func graphFilters(name string, fs []Filter) (ok bool) {
	for _, f := range fs {
		g, isGraph := f.(*FilterGraph)
		if !isGraph {
			panic(fmt.Sprintf("gfx.Builder.%s: a layer whose filters include a *FilterGraph holds only FilterGraphs, got %T", name, f))
		}
		if !g.valid() {
			return false
		}
	}
	return true
}

// graphReach is the root-space reach of a graph layer whose regions cover
// u in root space: every pixel of the regions can move to every other, so
// the reach spans them.
func graphReach(u Rect) float32 {
	r := max(u.Width(), u.Height())
	if !(r > 0) || math.IsInf(float64(r), 0) {
		return 0
	}
	return r
}
