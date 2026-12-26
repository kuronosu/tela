// Package protocols holds the Go bindings of the Wayland protocols Tela
// uses, generated from the XML files in xml/ by internal/platform/wayland/wlgen.
//
// The vendored protocol versions are wayland 1.26.0 (wayland.xml) and
// wayland-protocols 1.49 (xdg-shell, viewporter, fractional-scale-v1,
// xdg-decoration-unstable-v1, cursor-shape-v1, tablet-v2,
// text-input-unstable-v3, xdg-foreign-unstable-v2, linux-dmabuf-v1 (ADR-283),
// linux-drm-syncobj-v1 (staging, from 1.50, ADR-447),
// pointer-gestures-unstable-v1 (ADR-358), idle-inhibit-unstable-v1 (ADR-375),
// primary-selection-unstable-v1 (its protocol is wp_primary_selection_unstable_v1),
// and the staging xdg-activation-v1, xdg-dialog-v1,
// xdg-toplevel-icon-v1, xdg-session-management-v1 and
// ext-background-effect-v1, from the 1.49 release tarball). KDE's
// plasma-wayland-protocols are not vendored: their XML is
// LGPL-2.1-or-later (ADR-261). pointer-constraints-unstable-v1 and
// relative-pointer-unstable-v1 (ADR-404) are from 1.50. To add a protocol, copy its XML into xml/ and run
//
//	go generate ./internal/platform/wayland/...
//
// All protocols live in one package because they reference each other
// (xdg_shell uses wl_surface, cursor_shape_v1 uses tablet_v2). Names are the
// protocol names in CamelCase: wl_surface becomes WlSurface, its set_title
// request SetTitle, its enter event WlSurfaceEnterEvent with the handler
// setter SetEnterHandler, and its enums WlSurfaceError and friends.
//
// A connection is set up with wire.Dial, then NewWlDisplay(conn).GetRegistry().
// Globals are bound with WlRegistryBind. The files are only built on Linux.
package protocols

//go:generate go run ../wlgen -out . xml
