package win32

import (
	"image/color"
	"time"

	"github.com/kuronosu/tela/internal/platform"
)

// rawSettings are the values Windows keeps the system settings in, as the
// OS code (settings.go) reads them; settingsFrom turns them into the
// platform's SystemSettings.
type rawSettings struct {
	// AppsUseLightTheme is the AppsUseLightTheme DWORD of
	// HKCU\Software\Microsoft\Windows\CurrentVersion\Themes\Personalize;
	// 0 means the dark app mode. ThemeKnown is false when the value does
	// not exist (before Windows 10 1809, Wine): the light theme.
	AppsUseLightTheme uint32
	ThemeKnown        bool
	// ClientAreaAnimation is SPI_GETCLIENTAREAANIMATION: whether the
	// system plays animations inside windows. "Show animations in
	// Windows" turned off (the user asked for less motion) is
	// ReducedMotion.
	ClientAreaAnimation bool
	// DoubleClickMs is GetDoubleClickTime.
	DoubleClickMs uint32
	// Accent is the accent color (see accentFromABGR) when HasAccent is
	// set.
	Accent    color.NRGBA
	HasAccent bool
	// HighContrast is HCF_HIGHCONTRASTON of SPI_GETHIGHCONTRAST.
	HighContrast bool
	// TextScalePercent is the TextScaleFactor DWORD of
	// HKCU\Software\Microsoft\Accessibility ("Text size" in the Settings
	// app): 100 to 225; 0 when the value does not exist (100).
	TextScalePercent uint32
	// KeyboardCues is SPI_GETKEYBOARDCUES: "Underline access keys when
	// available".
	KeyboardCues bool
	Pointers     rawPointers
}

// rawPointers are the system's metrics (SM_) of what the user points with.
type rawPointers struct {
	// Digitizer is SM_DIGITIZER, MaximumTouches SM_MAXIMUMTOUCHES.
	Digitizer      uint32
	MaximumTouches int
	// MousePresent is SM_MOUSEPRESENT, Docked SM_SYSTEMDOCKED, and
	// SlateMode an SM_CONVERTIBLESLATEMODE of 0.
	MousePresent, Docked, SlateMode bool
	// Rotation is GetAutoRotationState, when RotationKnown is set (Windows 8).
	Rotation      uint32
	RotationKnown bool
}

const (
	smMousePresent         = 19
	smDigitizer            = 94
	smMaximumTouches       = 95
	smConvertibleSlateMode = 0x2003
	smSystemDocked         = 0x2004

	nidIntegratedTouch = 0x01
	nidExternalTouch   = 0x02
	nidReady           = 0x80

	arNoSensor     = 0x10
	arNotSupported = 0x20
	arLaptop       = 0x80
)

// pointersFrom is Chromium's rule (GetAvailablePointerAndHoverTypesImpl in
// ui/base/pointer/pointer_device_win.cc): a tablet in use as one has the finger
// alone, because SM_MOUSEPRESENT is rarely false; otherwise the touch screen and
// the mouse that the system reports.
//
// A tablet is one by IsDeviceUsedAsATablet (base/win/win_util.cc), but for its
// last condition: that PowerDeterminePlatformRoleEx says mobile or slate, which is
// of powrprof.dll, not one of the DLLs that Tela uses. SM_CONVERTIBLESLATEMODE is 0
// on many desktops, which have no rotation sensor. Without one known it is no
// tablet here.
func pointersFrom(r rawPointers) platform.PointerDevices {
	if r.MaximumTouches > 0 && !r.Docked && r.SlateMode &&
		r.RotationKnown && r.Rotation&(arNotSupported|arLaptop|arNoSensor) == 0 {
		return platform.PointersCoarse
	}
	touchscreen := r.Digitizer&nidReady != 0 && r.Digitizer&(nidIntegratedTouch|nidExternalTouch) != 0
	return platform.PointerDevicesOf(r.MousePresent, touchscreen)
}

// settingsFrom builds the platform settings from the values Windows keeps
// them in. It is pure: the OS code reads the values.
func settingsFrom(r rawSettings) platform.SystemSettings {
	return platform.SystemSettings{
		DarkMode:            r.ThemeKnown && r.AppsUseLightTheme == 0,
		LightMode:           r.ThemeKnown && r.AppsUseLightTheme != 0,
		ReducedMotion:       !r.ClientAreaAnimation,
		DoubleClickInterval: time.Duration(r.DoubleClickMs) * time.Millisecond,
		AccentColor:         r.Accent,
		HasAccentColor:      r.HasAccent,
		HighContrast:        r.HighContrast,
		TextScale:           textScaleFrom(r.TextScalePercent),
		AccessKeyCues:       r.KeyboardCues,
		Pointers:            pointersFrom(r.Pointers),
	}
}

// Windows' "Text size" slider goes from 100% to 225%.
const (
	minTextScalePercent = 100
	maxTextScalePercent = 225
)

// textScaleFrom converts the TextScaleFactor percentage to a factor: an
// absent value (0) is 100%, and values outside the slider's range are
// clamped to it.
func textScaleFrom(percent uint32) float64 {
	percent = min(max(percent, minTextScalePercent), maxTextScalePercent)
	return float64(percent) / 100
}

// accentFromABGR converts the DWORD of HKCU\Software\Microsoft\Windows\
// DWM\AccentColor, which holds 0xAABBGGRR, to an opaque color: the alpha
// byte is not an opacity there (it is 0xFF in practice).
func accentFromABGR(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v), G: uint8(v >> 8), B: uint8(v >> 16), A: 0xFF}
}

// accentFromARGB converts the color DwmGetColorizationColor returns,
// 0xAARRGGBB, to an opaque color (its alpha is the opacity of the
// colorization, not of the accent).
func accentFromARGB(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF}
}

// highContrast is HIGHCONTRASTW, the argument of SPI_GETHIGHCONTRAST.
type highContrast struct {
	size          uint32 // cbSize: must be set before the call
	flags         uint32 // dwFlags
	defaultScheme *uint16
}

const (
	spiGetHighContrast = 0x0042
	hcfHighContrastOn  = 0x00000001
)
