package core

import (
	"slices"
	"time"

	"github.com/kuronosu/tela/internal/anim"
	"github.com/kuronosu/tela/internal/style"
)

// Animations (ARCHITECTURE section 12): implicit CSS transitions and the
// keyframe animations of the animate-* classes, on the frame clock.
//
// # Model
//
// A box's computed style is the style its classes and props give it (the
// target: Compute's result, never changed afterwards). While a box
// animates, the style the pipeline uses (Box.cs) is a copy of the target
// with the animated properties replaced by their value at the time of the
// frame. The restyle that follows a change starts the transitions (below);
// the animation phase of the pipeline, Tree.Animate (phase 2), advances the
// running ones to the time of the frame (the Host passes the FrameEvent's
// time, so a headless clock controls everything) and installs the new
// style. A Tree whose frames carry no clock (Render, or Frame called
// without Animate) has no transitions: styles change at once.
//
// # Transitions
//
// A restyle compares the style before the change (the used style, which has
// the current value of a running transition) with the style after it, for
// each property of the new style's transition-property, and follows CSS
// Transitions Level 1, section 3: a changed property starts a transition
// from the current value with the new duration, timing function and delay;
// a running transition whose end value is still the target keeps going; one
// whose target changes is replaced by a transition from the current value,
// or, when the new target is the value the running one started from, by a
// shorter reversing one (anim.Transition.Reverse). A box that mounts does
// not transition. With reduced motion (the system setting or
// Config.ReducedMotion) transitions take no time: none starts and running
// ones end.
//
// Inherited properties (color, font size, and the SVG paints: fill, stroke
// and stroke-width) are the exception to "a restyle compares": a child
// restyled because its parent's inherited value changed follows the
// parent's current value and starts no transition for the values it
// inherits (nor for its currentColor borders, outlines and decorations
// while its text color is inherited). The values it sets
// itself in the same restyle (a group-hover: text color, say) transition
// as usual (followsParent).
//
// # What a frame of an animation invalidates
//
//   - opacity and transform (anim.ClassLayer): the box is a layer (a
//     deferred stacking context, layer.go) for as long as it animates, even
//     when its value passes through the identity. A tick marks the box for
//     painting (markPaint): no restyle, build or layout, only the
//     compositor's effects change, and damage limits the raster to the
//     box's old and new areas.
//   - colors and the border radius (ClassPaint): the layers that painted
//     the box are recorded again (record.go), without placing the boxes.
//     What they read is decided by the tracker of partial recording, which
//     compares the new style with the last one field by field (sameStyle),
//     not by the animation code: a change of any other field is seen too.
//   - shadows and filters (ClassInk): the boxes are placed again too, since
//     what the box paints extends beyond its border box (and the lists that
//     culled it may paint it now).
//   - inherited properties, sizes, spacing, insets and border widths
//     (ClassLayout, and the colors that children inherit): the box is styled
//     again every frame (stylePhase), which lays out and restyles the
//     children when needed. The SVG paints of a box without children, an
//     icon or a canvas, are inherited by nothing: they are like the colors
//     above.
//
// # Frames and idle
//
// After each frame, Tree.afterFrame asks the platform for another while an
// animation runs (animAfterFrame); when the last transition ends no more
// frames are requested and the app is idle. Infinite animations keep
// asking for as long as they are mounted. A keyframe animation on a box
// hidden with display: none (or inside such a box) is dormant: it asks for
// no frames, and starts again from the beginning when the box is shown, as
// in CSS. Boxes that are visible but off screen or scrolled out of view
// keep animating (the frames paint nothing and rasterize nothing).
// Tree.OnlyEndlessAnimations lets a test runner tell that all the frames
// asked for belong to infinite animations.

// animState is the animation state of a Tree.
type animState struct {
	tk anim.Ticker
	// driven reports that a frame clock drives the tree (a Host, or
	// Animate was called): transitions run. advanced reports that Animate
	// was called: the ticker has the time of a frame.
	driven, advanced bool
	// inherited is set while the children of a restyled box are styled:
	// they follow its inherited properties instead of transitioning them.
	inherited bool
	// instant: the styles computed now start no transition, and the
	// running ones whose target changes jump to it (a theme, scheme or
	// text scale change applies at once; ADR-276). A change sets it
	// (noteThemeChange) and the first frame that styles clears it
	// (instantSeen, afterFrame); a Scheme prop change does not set it, being
	// an ordinary change of the app's tree. keepFade
	// (Config.ThemeTransitions) turns it off.
	instant, instantSeen, keepFade bool
	// dormant are the boxes with keyframe animations that wait to be shown.
	dormant []*boxAnim
	// specs caches the parsed animation shorthands.
	specs map[string]specEntry
}

type specEntry struct {
	spec anim.Spec
	kfs  *anim.Keyframes
	err  string
}

// boxAnim is the animation state of one box: its running transitions and
// keyframe animation. It is an anim.Animator.
type boxAnim struct {
	bx *Box
	// target is the style the box would have without animations: the
	// result of the last restyle. Nil when nothing runs.
	target *style.ComputedStyle
	trans  []boxTransition
	kf     *kfRun
	// layer: an animation of opacity or transform is in progress, so the
	// box is a stacking context and a layer of its own (stacking).
	layer bool
	// dormant: the keyframes wait for the box to be displayed.
	dormant bool
	// dfr is the Deferred of the frames of a layer whose target dfrOf has
	// deferred props: the target's and animLayerDeferred (animStyle).
	dfr   []style.Deferred
	dfrOf *style.ComputedStyle
}

// boxTransition is a running transition with the styles it interpolates
// between. The end value is the target's.
type boxTransition struct {
	anim.Transition
	// from is the style before the change (immutable), radj the style
	// whose value is the reversing-adjusted start value.
	from, radj *style.ComputedStyle
	// to has the end value when the target sets none and the box shows one
	// all the same (shownPaint); nil otherwise.
	to *style.ComputedStyle
	// srgb: a fill or a stroke interpolates in sRGB (anim.PaintsLegacy).
	srgb bool
}

// kfRun is a running keyframe animation.
type kfRun struct {
	raw   string
	spec  anim.Spec
	kfs   *anim.Keyframes
	start time.Duration
	// held: animation-play-state is paused. The animation stays where it
	// was (hold is the time it had run) and asks for no frames; running
	// again continues from there, as in CSS Animations Level 1.
	held bool
	hold time.Duration
	// finished: the animation ended. It stays (with its raw shorthand) so
	// that a restyle does not start it again; a forwards fill keeps
	// applying its last keyframe.
	finished bool
}

// elapsed is the time the animation has run at now: the time of the pause
// while it is held.
func (k *kfRun) elapsed(now time.Duration) time.Duration {
	if k.held {
		return k.hold
	}
	return now - k.start
}

// play applies the play state of cs at now: pausing holds the elapsed
// time, running again moves the start so that the animation continues from
// it.
func (k *kfRun) play(cs *style.ComputedStyle, now time.Duration) {
	paused := cs.AnimProps.Set&style.AnimPlayState != 0 && cs.AnimProps.Paused
	switch {
	case paused && !k.held:
		k.held, k.hold = true, now-k.start
	case !paused && k.held:
		k.held, k.start = false, now-k.hold
	}
}

// animLayerDeferred marks the style of a box whose opacity or transform
// animates as having paint-phase deferred props (hasPhase), which makes
// the box a deferred layer (layer.go) that the animation only composites
// again; it applies nothing (style.ComputedStyle.Resolved skips it).
// animLayerOnly is the Deferred of such a style without props of its own
// (read-only, shared).
var (
	animLayerDeferred = style.Deferred{Phase: style.PhasePaint}
	animLayerOnly     = []style.Deferred{animLayerDeferred}
)

// animCurve converts a style's cubic-bezier to an anim curve.
func animCurve(c style.CubicBezier) anim.Curve {
	return anim.CubicBezier{X1: float64(c.X1), Y1: float64(c.Y1), X2: float64(c.X2), Y2: float64(c.Y2)}
}

func (ba *boxAnim) find(p anim.Prop) int {
	for i := range ba.trans {
		if ba.trans[i].Prop == p {
			return i
		}
	}
	return -1
}

// add adds a transition, in the order of the properties: a fill that is
// currentColor takes the text color of its step (anim.Blend).
func (ba *boxAnim) add(tr boxTransition) {
	ba.trans = append(ba.trans, tr)
	for i := len(ba.trans) - 1; i > 0 && ba.trans[i-1].Prop > tr.Prop; i-- {
		ba.trans[i-1], ba.trans[i] = ba.trans[i], ba.trans[i-1]
	}
}

func (ba *boxAnim) remove(i int) {
	ba.trans = slices.Delete(ba.trans, i, i+1)
}

// empty reports that the box has no animation to keep.
func (ba *boxAnim) empty() bool { return len(ba.trans) == 0 && ba.kf == nil }

// stateOf returns what the ticker should do with the box's animations once
// the finished ones were pruned (animStyle).
func (ba *boxAnim) stateOf() anim.State {
	if len(ba.trans) > 0 {
		return anim.Running
	}
	if k := ba.kf; k != nil && !k.finished && !k.held {
		if k.spec.Endless() {
			return anim.Endless
		}
		return anim.Running
	}
	return anim.Done
}

// stateAt is stateOf for a box whose finished animations were not pruned.
func (ba *boxAnim) stateAt(now time.Duration) anim.State {
	for i := range ba.trans {
		if now < ba.trans[i].End() {
			return anim.Running
		}
	}
	if k := ba.kf; k != nil && !k.finished && !k.held {
		if k.spec.Endless() {
			return anim.Endless
		}
		if end, _ := k.spec.End(); now-k.start < end {
			return anim.Running
		}
	}
	return anim.Done
}

// release forgets the animation state of a box that has none left.
func (ba *boxAnim) release() {
	ba.target, ba.layer = nil, false
	ba.dfr, ba.dfrOf = nil, nil
	if ba.empty() && !ba.dormant {
		ba.bx.anim = nil
	}
}

// animRestyle is called by restyle with the box's old style (nil for a new
// box) and the style just computed, the target. It starts, retargets and
// cancels the animations of the box and returns the style the box uses
// now: cs itself when nothing animates.
func (t *Tree) animRestyle(el *Element, bx *Box, old, cs *style.ComputedStyle) *style.ComputedStyle {
	ba := bx.anim
	if ba == nil && cs.Animation == "" && !t.mayTransition(old, cs) {
		return cs // the common case: nothing animates
	}
	if ba == nil {
		ba = &boxAnim{bx: bx}
		bx.anim = ba
	}
	now := t.anim.tk.Now()
	if old != nil {
		t.updateTransitions(ba, old, cs, now)
	}
	t.updateKeyframes(ba, el, cs, now)
	if ba.empty() && !ba.dormant {
		t.anim.tk.Remove(ba)
		ba.release()
		return cs
	}
	ba.target = cs
	u := t.animStyle(ba, cs, now)
	if ba.stateOf() == anim.Done {
		t.anim.tk.Remove(ba)
		ba.release()
		return u
	}
	if t.anim.driven {
		t.anim.tk.Add(ba) // a tree without a clock shows the first state
	}
	return u
}

// beforeChange returns the before-change style of a restyle from old to
// cs (CSS Transitions Level 1, 3): old, unless the box starts being
// rendered (it mounts, or its display: none or an ancestor's ends:
// showInside). Such a box has no
// before-change style, so it starts no transition (and running ones are
// cancelled), except from its starting style when its classes have
// starting: rules (CSS @starting-style, Tailwind's starting: variant): in
// is the input of cs, computed again with those rules.
func (t *Tree) beforeChange(bx *Box, old, cs *style.ComputedStyle, in style.Input) *style.ComputedStyle {
	shown := old != nil && bx.shownFrame == t.frame
	if old != nil && !shown && (old.Display != style.DisplayNone || cs.Display == style.DisplayNone) {
		return old
	}
	if cs.Display == style.DisplayNone {
		return nil // still not rendered
	}
	if old != nil {
		bx.shownFrame = t.frame // shown again (animBefore: a rerun enters again)
		if ba := bx.anim; ba != nil {
			ba.trans, ba.kf = nil, nil // what ran before ends, and keyframes start again
		}
	}
	if !bx.startingUse || !t.anim.driven || t.cx.ReducedMotion {
		return nil
	}
	in.Starting = true
	return style.Compute(&t.cx, in)
}

// showInside notes that the boxes inside el, whose display: none ended,
// start being rendered with it, but for those with a display: none of their
// own: they have no before-change style in this frame (beforeChange), so
// they enter from their starting style and their keyframes start again
// (CSS Animations Level 1, 3). Only the boxes that this changes style
// again. A Portal's content was rendered all along (portal.go).
func (t *Tree) showInside(el *Element) {
	for _, c := range el.children {
		if c.kind == elemPrimitive {
			bx := c.box
			if bx.portal || bx.cs == nil || bx.cs.Display == style.DisplayNone {
				continue
			}
			bx.shownFrame = t.frame
			if bx.startingUse || bx.anim != nil {
				t.markStyle(c)
			}
		}
		t.showInside(c)
	}
}

// mayTransition reports whether the change from old to cs may start a
// transition (a cheap test, so that boxes that only have a transition class
// allocate nothing when they restyle).
func (t *Tree) mayTransition(old, cs *style.ComputedStyle) bool {
	tr := cs.Transition
	if old == nil || tr.Properties == 0 || !t.anim.driven || t.cx.ReducedMotion || t.anim.instant {
		return false
	}
	if !(anim.Timing{Duration: tr.Duration, Delay: tr.Delay}).Runs() {
		return false
	}
	for p := anim.Prop(0); p < anim.NumProps; p++ {
		if tr.Properties&p.Mask() != 0 && !anim.Equal(p, old, cs) {
			return true
		}
	}
	return false
}

// updateTransitions implements CSS Transitions Level 1, 3.1 to 3.3, for the
// style change from old (the style before the change, which has the
// current value of a running transition) to cs.
func (t *Tree) updateTransitions(ba *boxAnim, old, cs *style.ComputedStyle, now time.Duration) {
	tr := cs.Transition
	enabled := t.anim.driven && !t.cx.ReducedMotion
	instant := enabled && t.anim.instant
	timing := anim.Timing{Duration: tr.Duration, Delay: tr.Delay, Curve: animCurve(tr.Timing)}
	for p := anim.Prop(0); p < anim.NumProps; p++ {
		i := ba.find(p)
		if instant {
			// A theme or scheme change: no transition starts, and a
			// running one whose target changed jumps to its end. One whose
			// target did not change keeps going.
			if i >= 0 && (ba.target == nil || !anim.Equal(p, ba.target, cs)) {
				ba.remove(i)
			}
			continue
		}
		if tr.Properties&p.Mask() == 0 || !enabled {
			// No matching transition-property (or no time): a running
			// transition is cancelled and the property takes its value.
			if i >= 0 {
				ba.remove(i)
			}
			continue
		}
		// A child restyled because its parent's inherited values changed
		// follows the values it takes from the parent; the ones it sets
		// itself transition like any other.
		// (A paint that it stops setting transitions to the inherited one, or
		// back to its own drawing: a group-hover:fill-* on an icon.)
		inherited := t.anim.inherited && followsParent(p, cs) && (!p.IsPaint() || followsParent(p, old))
		if i < 0 {
			if inherited {
				continue
			}
			// The before-change value of a property that does not
			// transition is its value in the previous target (the used
			// style also has keyframe values).
			before := old
			if ba.target != nil {
				before = ba.target
			}
			if anim.Equal(p, before, cs) || !timing.Runs() {
				continue
			}
			from, end := shownPaint(ba.bx, p, before), shownPaint(ba.bx, p, cs)
			if !anim.Equal(p, from, end) && anim.CanInterpolate(p, from, end) {
				ba.add(beginTransition(anim.Begin(p, timing, now), from, from, end, cs))
			}
			continue
		}
		run := &ba.trans[i]
		if ba.target != nil && anim.Equal(p, ba.target, cs) {
			continue // the target did not change: it keeps going
		}
		end := shownPaint(ba.bx, p, cs)
		prev := ba.target // the end value of the running transition
		if prev != nil {
			prev = shownPaint(ba.bx, p, prev)
		}
		switch {
		case inherited, !anim.CanInterpolate(p, old, end), !timing.Runs():
			ba.remove(i)
		case prev != nil && anim.Equal(p, prev, end):
			// The same target, which one of the styles sets and the other
			// does not: it keeps going.
			run.to = nil
			if end != cs {
				run.to = end
			}
		case anim.Equal(p, old, end):
			ba.remove(i)
		case anim.Equal(p, run.radj, end):
			// Back to where it came from: a shorter transition.
			rev := run.Reverse(timing, now)
			ba.trans[i] = beginTransition(rev, old, prev, end, cs)
		default:
			ba.trans[i] = beginTransition(anim.Begin(p, timing, now), old, old, end, cs)
		}
	}
}

// beginTransition returns the transition tr to the target cs from the value
// in from to the one in end, which is cs or the copy that shownPaint made
// of it. radj has the reversing-adjusted start value.
func beginTransition(tr anim.Transition, from, radj, end, cs *style.ComputedStyle) boxTransition {
	bt := boxTransition{Transition: tr, from: from, radj: radj}
	if end != cs {
		bt.to = end
	}
	bt.srgb = isFillOrStroke(tr.Prop) && anim.PaintsLegacy(tr.Prop, from, end)
	return bt
}

func isFillOrStroke(p anim.Prop) bool { return p == anim.PropFill || p == anim.PropStroke }

// followsParent reports whether the value of p in cs is not the element's
// own but its parent's: an inherited property the element does not set
// (color, font size, decoration color, the SVG paints), or a color that is
// currentColor (borders, outlines, decorations; Tela resolves it when the
// style is computed) while the text color is inherited. A value set
// relative to the
// parent's (an em font size, text-current/50) counts as the element's own
// font size but not as its own text color (TextColorSet; ADR-082).
func followsParent(p anim.Prop, cs *style.ComputedStyle) bool {
	switch p {
	case anim.PropColor:
		return !cs.TextColorSet
	case anim.PropFontSize:
		return !cs.FontSizeSet
	case anim.PropDecorationColor:
		if cs.DecorationInherited {
			return true
		}
		fallthrough
	case anim.PropBorderColor, anim.PropOutlineColor:
		return cs.CurrentColors&p.Mask() != 0 && !cs.TextColorSet
	case anim.PropFill, anim.PropStroke, anim.PropStrokeWidth:
		return cs.PaintsSet&p.Mask() == 0
	}
	return false
}

// updateKeyframes starts, keeps or cancels the keyframe animation of the
// box for the animation shorthand of cs.
func (t *Tree) updateKeyframes(ba *boxAnim, el *Element, cs *style.ComputedStyle, now time.Duration) {
	raw := cs.Animation
	if raw == "" {
		ba.kf, ba.dormant = nil, false
		return
	}
	if ba.dormant {
		if !t.shown(el, cs) {
			return // still hidden
		}
		ba.dormant = false
	}
	if ba.kf != nil && ba.kf.raw == raw {
		// New animation longhands (delay, duration, count...) change the
		// timing of the running animation without restarting it (CSS
		// Animations Level 1): the time it has run is kept, so a new
		// duration changes the progress (as in Chromium), and a finished
		// animation that the new timing makes active runs again.
		if e := t.animSpec(raw); e.err == "" {
			ba.kf.spec = withAnimProps(e.spec, cs)
			ba.kf.finished = false
		}
		ba.kf.play(cs, now)
		return
	}
	e := t.animSpec(raw)
	if e.err != "" {
		if t.once("anim:" + e.err) {
			t.logf("tela: %s (in the animation of a <%v>)", e.err, ba.bx.kind)
		}
		ba.kf = nil
		return
	}
	spec := withAnimProps(e.spec, cs)
	ba.kf = &kfRun{raw: raw, spec: spec, kfs: e.kfs, start: now}
	ba.kf.play(cs, now)
}

// withAnimProps is spec, an animation shorthand, with the longhands the
// classes of cs set instead (animation-delay, duration-*, ease-*, repeat-*,
// direction-*, fill-mode-*).
func withAnimProps(spec anim.Spec, cs *style.ComputedStyle) anim.Spec {
	if cs.AnimationDelaySet {
		spec.Delay = cs.AnimationDelay
	}
	p := &cs.AnimProps
	if p.Set&style.AnimDuration != 0 {
		spec.Duration = p.Duration
	}
	if p.Set&style.AnimTiming != 0 {
		spec.Curve = animCurve(p.Timing)
	}
	if p.Set&style.AnimIterations != 0 {
		spec.Iterations = p.Iterations
	}
	if p.Set&style.AnimDirection != 0 {
		switch p.Direction {
		case "reverse":
			spec.Direction = anim.DirectionReverse
		case "alternate":
			spec.Direction = anim.DirectionAlternate
		case "alternate-reverse":
			spec.Direction = anim.DirectionAlternateReverse
		default:
			spec.Direction = anim.DirectionNormal
		}
	}
	if p.Set&style.AnimFillMode != 0 {
		switch p.Fill {
		case "forwards":
			spec.Fill = anim.FillForwards
		case "backwards":
			spec.Fill = anim.FillBackwards
		case "both":
			spec.Fill = anim.FillBoth
		default:
			spec.Fill = anim.FillNone
		}
	}
	return spec
}

// animSpec parses (once) an animation shorthand and resolves its keyframes.
func (t *Tree) animSpec(raw string) specEntry {
	if e, ok := t.anim.specs[raw]; ok {
		return e
	}
	var e specEntry
	spec, err := anim.ParseSpec(raw)
	switch {
	case err != nil:
		e.err = `invalid animation "` + raw + `": ` + err.Error()
	case spec.Name == "":
		e.err = `the animation "` + raw + `" names no keyframes; use animate-spin, animate-ping, animate-pulse or animate-bounce`
	default:
		kfs, ok := anim.Builtin(spec.Name)
		if !ok {
			e.err = `unknown keyframes "` + spec.Name + `" in the animation "` + raw + `"; the built-in ones are spin, ping, pulse and bounce`
			break
		}
		e.spec, e.kfs = spec, kfs
	}
	if t.anim.specs == nil {
		t.anim.specs = map[string]specEntry{}
	}
	t.anim.specs[raw] = e
	return e
}

// animStyle returns the style of the box at now: a copy of target with the
// running animations applied, or target when none applies. Finished
// transitions and keyframe animations are marked or removed from ba, and
// ba.layer is updated. The copy is made once something applies.
func (t *Tree) animStyle(ba *boxAnim, target *style.ComputedStyle, now time.Duration) *style.ComputedStyle {
	var u *style.ComputedStyle
	own := func() {
		if u == nil {
			u = new(style.ComputedStyle)
			*u = *target
		}
	}
	layer := false
	for i := 0; i < len(ba.trans); {
		tr := &ba.trans[i]
		eased, done := tr.Progress(now)
		if done {
			ba.remove(i)
			continue
		}
		own()
		to := target
		if tr.to != nil {
			to = tr.to
		}
		if isFillOrStroke(tr.Prop) {
			anim.BlendPaint(tr.Prop, u, tr.from, to, eased, tr.srgb)
		} else {
			anim.Blend(tr.Prop, u, tr.from, to, eased)
		}
		layer = layer || tr.Prop.Class() == anim.ClassLayer
		i++
	}
	if k := ba.kf; k != nil {
		holds := k.spec.Fill == anim.FillForwards || k.spec.Fill == anim.FillBoth
		if !k.finished || holds {
			p, phase, applies := k.spec.Progress(k.elapsed(now))
			if phase == anim.PhaseAfter {
				k.finished = true
			}
			layer = layer || !k.finished
			if applies {
				own()
				v := k.kfs.At(p, k.spec.Curve, u.Opacity)
				if v.HasOpacity {
					u.Opacity = v.Opacity
				}
				if v.HasTransform {
					u.Transform = anim.ComposeTransform(u.Transform, v.Transform)
				}
			}
		}
	}
	ba.layer = layer
	if layer {
		own()
		if len(target.Deferred) == 0 {
			u.Deferred = animLayerOnly
		} else {
			// Made once per target, so that the frames share it like the
			// rest of the target (record.go compares slices by identity).
			if ba.dfrOf != target {
				ba.dfrOf, ba.dfr = target, append(slices.Clip(target.Deferred), animLayerDeferred)
			}
			u.Deferred = ba.dfr
		}
	}
	if u == nil {
		return target
	}
	return u
}

// Advance implements anim.Animator: it moves the box's animations to now
// and installs the style they give.
func (ba *boxAnim) Advance(now time.Duration) anim.State {
	bx := ba.bx
	t := bx.tree
	el := bx.el
	if el == nil || !el.mounted || bx.cs == nil || ba.target == nil {
		return anim.Done
	}
	if k := ba.kf; k != nil && !k.finished && !t.rendered(el) {
		// Hidden by display: none: the keyframes wait to be shown.
		ba.kf, ba.dormant = nil, true
		t.anim.dormant = append(t.anim.dormant, ba)
	}
	// Properties that other boxes inherit or that change the layout need
	// the whole style phase, which also applies the end values.
	for i := range ba.trans {
		p := ba.trans[i].Prop
		if p.Inherited() && !(p.IsPaint() && len(el.children) == 0) || p.Class() == anim.ClassLayout {
			t.markStyle(el)
			return ba.stateAt(now)
		}
	}
	old := bx.cs
	u := t.animStyle(ba, ba.target, now)
	t.animApply(bx, old, u)
	state := ba.stateOf()
	if state == anim.Done {
		ba.release()
	}
	return state
}

// animApply installs u, the style of a frame of an animation, as the box's
// used style, invalidating only what its difference from old needs. What
// the lists read is decided where it is for every other change (record.go:
// noteStyle, and for a box with paint-phase deferred props notePlaced once
// they are resolved again): the animation only tells what moves the box's
// ink and whether its style changed at all.
func (t *Tree) animApply(bx *Box, old, u *style.ComputedStyle) {
	if old == u {
		return
	}
	bx.cs = u
	t.markPlace(bx)
	if bx.kind == style.KindCanvas {
		bx.med.cnv.queue() // canvas.go
	}
	t.semStyled(bx, old, u)
	changed := !sameStyle(old, u, false)
	inkCh := false
	for p := anim.Prop(0); p < anim.NumProps; p++ {
		if p.Class() == anim.ClassInk && !anim.Equal(p, old, u) {
			inkCh = true
			break
		}
	}
	wasDeferred := bx.deferPaint
	bx.deferPaint = paintsLate(u) || layoutActive(bx)
	if !bx.deferPaint {
		dropObserver(bx.paintObs)
	}
	if bx.fld != nil {
		t.fieldRestyled(bx.fld, old, u)
	}
	if bx.pcs != nil && !bx.deferPaint {
		prev := bx.pcs
		bx.pcs = u
		t.semPainted(bx, prev)
	}
	L := &t.lay
	same := wasDeferred == bx.deferPaint
	switch {
	case !same:
		// The box starts or stops being a layer: the boxes are placed
		// again, and the lists that place it see it (record.go).
		L.needPlace = true
		t.repaint = true
	case inkCh, hasOutline(old) != hasOutline(u):
		// It paints beyond its border box, or starts or stops painting an
		// outline (a color from transparent): the boxes are placed again
		// (their inks, what the lists culled, the outline items).
		L.needPlace = true
		t.repaint = true
	case bx.pcs != nil && !bx.deferPaint && t.inTree(bx) && !(&painter{t: t, scale: float64(t.scale)}).sameEdge(bx):
		// It starts or stops being an edge box (insets.go).
		L.needPlace = true
		t.repaint = true
	case changed:
		t.repaint = true
	}
	if same || bx.inPara != nil {
		// The layers that read what changed are recorded again
		// (record.go), those of the paragraph of an inline element.
		t.noteStyle(bx, old)
	}
	if bx.deferPaint && changed {
		// The compositor applies the layer's new opacity and transform;
		// update resolves its deferred props, and what its lists read of
		// them is compared then.
		t.markPaint(bx)
	}
}

// animateStyles is the style part of the animation phase: it advances the
// transitions and keyframe animations to now, the time of the frame.
func (t *Tree) animateStyles(now time.Duration) {
	t.anim.driven, t.anim.advanced = true, true
	// The marks of the animations belong to the frame the Host runs next:
	// they do not ask for another.
	was := t.inFrame
	t.inFrame = true
	t.anim.tk.Advance(now)
	// Exits whose transitions ended this frame unmount (presence.go).
	t.checkExits(t.anim.tk.Now(), false)
	t.inFrame = was
}

// animAfterFrame asks for the next frame while an animation runs, and wakes
// the keyframe animations of boxes that were shown.
func (t *Tree) animAfterFrame() {
	if len(t.anim.dormant) > 0 {
		t.wakeDormant()
	}
	if t.anim.tk.Active() {
		t.requestFrame()
	}
}

// requestFrame asks the platform for a frame without marking any work.
func (t *Tree) requestFrame() {
	if t.asked || t.onDirty == nil {
		return
	}
	t.asked = true
	t.onDirty()
}

// wakeDormant restarts the keyframe animations of the boxes that are
// displayed again.
func (t *Tree) wakeDormant() {
	live := t.anim.dormant[:0]
	for _, ba := range t.anim.dormant {
		bx := ba.bx
		switch {
		case bx.el == nil || !bx.el.mounted || !ba.dormant:
		case t.rendered(bx.el):
			t.markStyle(bx.el) // the restyle starts the animation again
		default:
			live = append(live, ba)
		}
	}
	clear(t.anim.dormant[len(live):])
	t.anim.dormant = live
}

// rendered reports whether the element and its ancestors are displayed
// (none of them is display: none). The ones above a Portal do not count:
// its content is displayed all the same.
func (t *Tree) rendered(el *Element) bool {
	return t.shown(el, el.box.cs)
}

// shown is rendered for an element whose own style is cs (the one about to
// be installed).
func (t *Tree) shown(el *Element, cs *style.ComputedStyle) bool {
	if cs == nil || cs.Display == style.DisplayNone {
		return false
	}
	for e := el; !isPortal(e); {
		if e = e.styleParent(); e == nil {
			break
		}
		if e.box == nil || e.box.cs == nil || e.box.cs.Display == style.DisplayNone {
			return false
		}
	}
	return true
}

// OnlyEndlessAnimations reports that every animation that needs frames is
// infinite and nothing else does: the frames an app asks for belong to
// spinners and pulses, which nothing waits for (telatest does not wait for
// them).
func (t *Tree) OnlyEndlessAnimations() bool {
	return t.anim.tk.OnlyEndless() && !t.changed && !t.repaint && !t.scrollAnimating()
}

// Animating reports whether an animation or transition is running or
// waiting for a frame.
func (t *Tree) Animating() bool { return t.anim.tk.Active() }

// dropAnim removes the animations of a box that leaves the tree.
func (t *Tree) dropAnim(bx *Box) {
	if ba := bx.anim; ba != nil {
		t.anim.tk.Remove(ba)
		ba.target, ba.layer, ba.dormant = nil, false, false
		bx.anim = nil
	}
}
