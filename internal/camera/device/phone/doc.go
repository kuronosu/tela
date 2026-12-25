// Package phone is what the camera drivers of iOS and Android have in common
// (ADR-391): the contract of a device.Driver over the few things that a [System]
// does. It chooses the camera, asks for the permission before the first one
// opens, stops the cameras while the app is away and has them opened again when
// it is back, and drops the pictures that the app has no time for.
package phone
