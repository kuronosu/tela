package style

func registerInteraction(r *registry) {
	cursors := map[string]Op{}
	for i, name := range cursorNames {
		c := Cursor(i)
		cursors[name] = op(func(e *env) { e.s.Cursor = c })
	}
	r.enum("cursor", false, cursors)

	r.enum("pointer-events", false, map[string]Op{
		"none": op(func(e *env) { e.s.PointerEvents = PointerEventsNone }),
		"auto": op(func(e *env) { e.s.PointerEvents = PointerEventsAuto }),
	})
	r.enum("select", false, map[string]Op{
		"none": op(func(e *env) { e.s.UserSelect = UserSelectNone }),
		"text": op(func(e *env) { e.s.UserSelect = UserSelectText }),
		"all":  op(func(e *env) { e.s.UserSelect = UserSelectAll }),
		"auto": op(func(e *env) { e.s.UserSelect = UserSelectAuto }),
	})

	r.enum("touch", false, touchClasses())

	// Scrolling. scroll-auto and scroll-smooth are Tailwind's
	// scroll-behavior; scroll-instant and scrollbar-* are Tela's own.
	r.enum("scroll", false, map[string]Op{
		"auto":    op(func(e *env) { e.s.ScrollBehavior = ScrollBehaviorAuto }),
		"smooth":  op(func(e *env) { e.s.ScrollBehavior = ScrollBehaviorSmooth }),
		"instant": op(func(e *env) { e.s.ScrollBehavior = ScrollBehaviorInstant }),
	})
	r.enum("scrollbar", false, map[string]Op{
		"classic": op(func(e *env) { e.s.Scrollbar = ScrollbarClassic }),
		"overlay": op(func(e *env) { e.s.Scrollbar = ScrollbarOverlay }),
	})
	for _, root := range []string{"overscroll", "overscroll-x", "overscroll-y"} {
		keys := map[string]Op{}
		for i, name := range overscrollNames {
			v := Overscroll(i)
			switch root {
			case "overscroll":
				keys[name] = op(func(e *env) { e.s.OverscrollX, e.s.OverscrollY = v, v })
			case "overscroll-x":
				keys[name] = op(func(e *env) { e.s.OverscrollX = v })
			default:
				keys[name] = op(func(e *env) { e.s.OverscrollY = v })
			}
		}
		r.enum(root, false, keys)
	}

	// Fragmentation (ADR-328): where pages may break. The column values
	// break columns only, which Tela does not lay out: they are auto, as
	// in CSS outside a multi-column container.
	for _, root := range []string{"break-before", "break-after"} {
		keys := map[string]Op{}
		for name, v := range map[string]Break{
			"auto": BreakAuto, "avoid": BreakAvoid, "avoid-page": BreakAvoid, "column": BreakAuto,
			"page": BreakPage, "all": BreakPage, "left": BreakPage, "right": BreakPage,
		} {
			if root == "break-before" {
				keys[name] = op(func(e *env) { e.s.BreakBefore = v })
			} else {
				keys[name] = op(func(e *env) { e.s.BreakAfter = v })
			}
		}
		r.enum(root, false, keys)
	}
	r.enum("break-inside", false, map[string]Op{
		"auto":         op(func(e *env) { e.s.BreakInside = BreakAuto }),
		"avoid":        op(func(e *env) { e.s.BreakInside = BreakAvoid }),
		"avoid-page":   op(func(e *env) { e.s.BreakInside = BreakAvoid }),
		"avoid-column": op(func(e *env) { e.s.BreakInside = BreakAuto }),
	})

	// Text fields: caret-color and field-sizing.
	r.colorUtil("caret", slotCaret, nil)
	r.enum("field-sizing", false, map[string]Op{
		"content": op(func(e *env) { e.s.FieldSizing = FieldSizingContent }),
		"fixed":   op(func(e *env) { e.s.FieldSizing = FieldSizingFixed }),
	})

	// The picture kept while the transform changes (ADR-359).
	r.static("will-change-transform", op(func(e *env) { e.s.WillChange = true }))
	r.static("will-change-auto", op(func(e *env) { e.s.WillChange = false }))

	// Accepted and ignored: Tela always uses border-box and has no native
	// controls or compositor hints to configure.
	// Marker classes: they style nothing, but variants refer to them.
	r.static("group", Op{})
	r.static("peer", Op{})

	r.static("box-border", Op{})
	r.static("appearance-none", Op{})
	r.static("appearance-auto", Op{})
	// Textarea draws no resize grip, so turning it off changes nothing;
	// resize, resize-x and resize-y stay unsupported.
	r.static("resize-none", Op{})
}

// registerUnsupported lists Tailwind features that Tela does not
// implement, with what to use instead (ARCHITECTURE section 10).
func registerUnsupported(r *registry) {
	const flexOrGrid = "floats are not supported; use flex or grid"
	for _, k := range []string{"float", "clear"} {
		r.unsupported[k] = flexOrGrid
	}
	r.unsupported["table"] = "tables are not supported; use the kit Table component, or build the layout with grid"
	r.unsupported["inline-table"] = r.unsupported["table"]
	r.unsupported["list-item"] = "list items are not supported; use regular nodes"
	r.unsupported["list"] = "list styling is not supported; use regular nodes"
	r.unsupported["box-content"] = "content-box is not supported: boxes are always border-box"
	r.unsupported["space-x-reverse"] = "space-*-reverse is not supported; use flex-row-reverse or flex-col-reverse"
	r.unsupported["space-y-reverse"] = r.unsupported["space-x-reverse"]
	r.unsupported["columns"] = "multi-column layout is not supported; use grid"
	r.unsupported["hyphens"] = "only hyphens-none, hyphens-manual and hyphens-auto are supported"
	r.unsupported["indent"] = "text-indent is not supported yet; use padding"
	r.unsupported["align"] = "only align-baseline, align-top, align-middle, align-bottom, align-text-top and align-text-bottom are supported (on inline-block, inline-flex and inline images in text); use flex alignment (items-center) otherwise"
	r.unsupported["accent"] = "accent-color is not supported; style the control with classes"
	r.unsupported["perspective"] = "3D transforms are not supported; Tela transforms are 2D"
	r.unsupported["transform-3d"] = r.unsupported["perspective"]
	r.unsupported["backface"] = r.unsupported["perspective"]
	r.unsupported["rotate-x"] = r.unsupported["perspective"]
	r.unsupported["rotate-y"] = r.unsupported["perspective"]
	r.unsupported["rotate-z"] = r.unsupported["perspective"]
	r.unsupported["translate-z"] = r.unsupported["perspective"]
	r.unsupported["scale-z"] = r.unsupported["perspective"]
	r.unsupported["scroll"] = "scroll snapping and scroll margins are not supported yet"
	r.unsupported["snap"] = r.unsupported["scroll"]
	r.unsupported["resize"] = "resizable elements are not supported"
	r.unsupported["will-change"] = "only will-change-transform and will-change-auto are supported: Tela needs no hint for the rest"
	r.unsupported["clip-path"] = "clip-path has no utility class; write the arbitrary property, e.g. [clip-path:circle(50%)] or [clip-path:polygon(0_0,100%_0,100%_80%,0_100%)]"
	r.unsupported["forced-color-adjust"] = "forced colors are not supported"
	r.unsupported["contain"] = "CSS containment is not supported"
	r.unsupported["content-visibility"] = "content-visibility is not supported; use VirtualList"
	r.unsupported["decoration-clone"] = "box-decoration-break is not supported"
	r.unsupported["decoration-slice"] = r.unsupported["decoration-clone"]
	r.unsupported["border-spacing"] = "tables are not supported"
	r.unsupported["border-collapse"] = "tables are not supported"
}
