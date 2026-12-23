//go:build !js

package core

// aheadInput is nothing: only a page shows an app before its program runs.
func aheadInput() aheadState { return aheadState{} }
