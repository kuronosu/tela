// Package avcapture is the cameras of an iPhone and an iPad (ADR-391): an
// AVCaptureSession with a video data output, through purego. The rest of the
// driver is package phone's.
//
// The system turns the pictures upright (the connection of the output), as only
// it knows how the sensor of each camera is mounted: that of the front is
// mounted another way since the iPhone 17.
//
// AVFoundation raises an exception, which ends the app, for a value that it does
// not support, so everything is asked for before it is set.
//
// References: AVCaptureSession.h, AVCaptureDevice.h, AVCaptureOutput.h and
// AVCaptureVideoDataOutput.h of the SDKs of iOS 15 to 18, the documentation of
// AVCaptureDevice.RotationCoordinator for iOS 27, and VisionCamera for how the
// devices behave.
package avcapture

import (
	"errors"
	"fmt"
	"math"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/camera/device/phone"
)

const usageKey = "NSCameraUsageDescription"

// cmTime is a CMTime.
type cmTime struct {
	value int64
	scale int32
	flags uint32 // 1 is valid
	epoch int64
}

// duration is that of a picture at a rate. It is false unless the rate is in one
// of the ranges, the ends included, also after it is rounded.
func duration(rate float64, ranges []phone.Rate) (cmTime, bool) {
	if !(rate > 0) {
		return cmTime{}, false
	}
	const scale = 600000
	tries := []cmTime{{value: int64(math.Ceil(scale / rate)), scale: scale, flags: 1}, {value: int64(scale / rate), scale: scale, flags: 1}}
	if whole := math.Round(rate); math.Abs(rate-whole) < 1e-6 {
		tries = []cmTime{{value: 1, scale: int32(whole), flags: 1}} // the exact one
	}
	for _, t := range tries {
		for _, r := range ranges {
			if is := float64(t.scale) / float64(t.value); is >= r.Low-1e-6 && is <= r.High+1e-6 {
				return t, true
			}
		}
	}
	return cmTime{}, false
}

// AVAuthorizationStatus.
const (
	notDetermined = 0
	restricted    = 1
	authorized    = 3
)

// allowed is what a status says, and ask whether the user is to be asked.
func allowed(status int, usage string) (ask bool, err error) {
	switch {
	case usage == "":
		return false, fmt.Errorf("%w: its Info.plist has no %s, and iOS ends an app that asks without one; build it with CAMERA=\"why the app uses the camera\"", device.ErrPermission, usageKey)
	case status == authorized:
		return false, nil
	case status == notDetermined:
		return true, nil
	case status == restricted:
		return false, fmt.Errorf("%w: a profile or the parental controls of this device forbid it", device.ErrPermission)
	}
	return false, errDenied()
}

func errDenied() error {
	return fmt.Errorf("%w: the user said no (Settings, Privacy & Security, Camera)", device.ErrPermission)
}

// interruption is why a session stopped (AVCaptureSessionInterruptionReason),
// or nil when it is not for the app to know: in the background, which the
// driver sees to, or because of the microphone, which it does not use.
func interruption(reason uint64) error {
	switch reason {
	case 1, 2: // VideoDeviceNotAvailableInBackground, AudioDeviceInUseByAnotherClient
		return nil
	case 3: // VideoDeviceInUseByAnotherClient
		return device.ErrInUse
	case 4: // VideoDeviceNotAvailableWithMultipleForegroundApps
		return fmt.Errorf("%w: iOS lets no app use it beside another one", device.ErrInUse)
	case 5: // VideoDeviceNotAvailableDueToSystemPressure
		return errors.New("camera: the system stopped it, because the device is too hot")
	}
	return fmt.Errorf("camera: the system stopped it (AVCaptureSessionInterruptionReason %d)", reason)
}

// mediaServicesReset is AVErrorMediaServicesWereReset: what there was is gone,
// and may be made again.
const mediaServicesReset = -11819
