package mfapi

import (
	"errors"
	"testing"
)

func TestHRESULT(t *testing.T) {
	if err := OK.Check("nothing"); err != nil {
		t.Error(err)
	}
	if err := HRESULT(1).Check("S_FALSE"); err != nil {
		t.Error(err)
	}
	err := EAccessDenied.Check("IMFActivate::ActivateObject")
	if !errors.Is(err, EAccessDenied) || err.Error() != "IMFActivate::ActivateObject: E_ACCESSDENIED (0x80070005)" {
		t.Error(err)
	}
	if s := HRESULT(0x8000FFFF).Error(); s != "0x8000FFFF" {
		t.Error(s)
	}
}
