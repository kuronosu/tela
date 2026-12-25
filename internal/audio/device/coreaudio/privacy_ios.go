package coreaudio

import (
	"fmt"

	"github.com/kuronosu/tela/internal/audio/device"
	"github.com/kuronosu/tela/internal/darwin"
	"github.com/kuronosu/tela/internal/darwin/privacy"
)

// infoValue is a value of the app's Info.plist, 0 for none. A pool is open.
func infoValue(key string) darwin.ID {
	bundle := darwin.SendClass(darwin.GetClass("NSBundle"), darwin.Sel("mainBundle"))
	return darwin.Send(bundle, darwin.Sel("objectForInfoDictionaryKey:"), darwin.AutoString(key))
}

// askMicrophone asks as package privacy does on a Mac, but for whom TCC holds
// responsible: here that is always the app, which is a bundle.
func (p *phone) askMicrophone() error {
	end := darwin.Pool()
	usage := darwin.GoString(infoValue(privacy.Microphone.Usage))
	status := darwin.SendInt(darwin.ID(darwin.GetClass("AVCaptureDevice")), darwin.Sel("authorizationStatusForMediaType:"), mediaAudio)
	end()
	switch {
	case usage == "":
		return fmt.Errorf("%w: its Info.plist has no %s, and iOS ends an app that asks without one; declare Services.Microphone in its tela.App", device.ErrPermission, privacy.Microphone.Usage)
	case status == privacy.Authorized:
		return nil
	case status == privacy.Restricted:
		return fmt.Errorf("%w: a profile or the parental controls of this device forbid it", device.ErrPermission)
	case status == privacy.NotDetermined && requestMicrophone():
		return nil
	}
	return fmt.Errorf("%w: the user said no (Settings, Privacy & Security, Microphone)", device.ErrPermission)
}

// requestMicrophone shows the question and waits for the answer.
func requestMicrophone() bool {
	answer := make(chan bool, 1)
	// The handler runs on a queue of the system's.
	block := darwin.NewBlock(func(_ darwin.Block, granted bool) { answer <- granted })
	end := darwin.Pool()
	darwin.SendClass(darwin.GetClass("AVCaptureDevice"), darwin.Sel("requestAccessForMediaType:completionHandler:"), mediaAudio, block)
	end()
	block.Release() // the method copied it
	return <-answer
}
