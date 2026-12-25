package webpad

import "testing"

func TestUserName(t *testing.T) {
	for id, want := range map[string]string{
		"Xbox 360 Controller (STANDARD GAMEPAD Vendor: 045e Product: 028e)": "Xbox 360 Controller",
		"Xbox 360 Controller (XInput STANDARD GAMEPAD)":                     "Xbox 360 Controller",
		"045e-028e-Microsoft X-Box 360 pad":                                 "Microsoft X-Box 360 pad",
		"54c-ce6-DualSense Wireless Controller":                             "DualSense Wireless Controller",
		"Xbox Wireless Controller Extended Gamepad":                         "Xbox Wireless Controller",
		"xinput":               "xinput",
		"Pad (Wireless)":       "Pad (Wireless)",
		"8BitDo-Pro-2 (Stick)": "8BitDo-Pro-2 (Stick)",
		"045e-028e-":           "045e-028e-",
		"":                     "",
	} {
		if got := userName(id); got != want {
			t.Errorf("userName(%q) = %q, want %q", id, got, want)
		}
	}
}
