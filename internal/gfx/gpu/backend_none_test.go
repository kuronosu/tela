//go:build !js && !(telagpu && (linux || windows || ios))

package gpu

// hasBackend reports whether this build has a device backend.
const hasBackend = false
