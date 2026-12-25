//go:build darwin

package darwin

import (
	"sync"

	"github.com/ebitengine/purego/objc"
)

// The GameController framework, for the gamepads (ADR-407), and CoreHaptics,
// which shakes them. All that is used of them exists since macOS 11.3.

const (
	frameworkGameController = "/System/Library/Frameworks/GameController.framework/GameController"
	frameworkCoreHaptics    = "/System/Library/Frameworks/CoreHaptics.framework/CoreHaptics"
)

// GCSystemGestureState values (GCControllerElement.h).
const (
	GCSystemGestureStateEnabled  = 0
	GCSystemGestureStateDisabled = 2
)

// Haptics are NSString constants of the two frameworks.
type Haptics struct {
	LeftHandle, RightHandle ID // GCHapticsLocality...
	Continuous              ID // CHHapticEventTypeHapticContinuous
	Intensity               ID // CHHapticEventParameterIDHapticIntensity
}

var gc struct {
	once        sync.Once
	err         error
	haptics     Haptics
	sendFloat32 func(id ID, sel SEL) float32
	newQueue    func(label string, attr uintptr) uintptr
}

// LoadGameController opens the framework once, after Load; an error means
// macOS lacks it.
func LoadGameController() error {
	gc.once.Do(func() {
		gc.err = loadOptional(frameworkGameController, func(lib uintptr) {
			gc.haptics.LeftHandle = ID(symbolValue(lib, "GCHapticsLocalityLeftHandle"))
			gc.haptics.RightHandle = ID(symbolValue(lib, "GCHapticsLocalityRightHandle"))
			if objc.GetClass("GCController") == 0 {
				panic("no class GCController")
			}
		})
		for path, f := range map[string]func(lib uintptr){
			libObjC:   func(lib uintptr) { bind(&gc.sendFloat32, lib, "objc_msgSend") },
			libSystem: func(lib uintptr) { bind(&gc.newQueue, lib, "dispatch_queue_create") },
		} {
			if err := loadOptional(path, f); err != nil && gc.err == nil {
				gc.err = err
			}
		}
	})
	return gc.err
}

var ch struct {
	once sync.Once
	err  error
}

// LoadCoreHaptics opens the framework once, after LoadGameController; an error
// means macOS lacks it.
func LoadCoreHaptics() (Haptics, error) {
	ch.once.Do(func() {
		ch.err = loadOptional(frameworkCoreHaptics, func(lib uintptr) {
			gc.haptics.Continuous = ID(symbolValue(lib, "CHHapticEventTypeHapticContinuous"))
			gc.haptics.Intensity = ID(symbolValue(lib, "CHHapticEventParameterIDHapticIntensity"))
			for _, class := range [...]string{"CHHapticEvent", "CHHapticEventParameter", "CHHapticPattern"} {
				if objc.GetClass(class) == 0 {
					panic("no class " + class)
				}
			}
		})
	})
	return gc.haptics, ch.err
}

// SendFloat32 sends sel, without arguments, and returns a float result
// (SendFloat's is a double). Call it after LoadGameController.
func SendFloat32(id ID, sel SEL) float32 { return gc.sendFloat32(id, sel) }

// NewSerialQueue returns a dispatch queue (+1) that runs its blocks one at a
// time on threads of the system's. Call it after LoadGameController.
func NewSerialQueue(label string) uintptr { return gc.newQueue(label, 0) }
