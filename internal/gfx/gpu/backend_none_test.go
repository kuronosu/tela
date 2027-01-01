//go:build !js && (telacpu || !(amd64 || arm64) || !(linux || windows || ios))

package gpu

// hasBackend reports whether this build has a device backend.
const hasBackend = false
