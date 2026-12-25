//go:build darwin

package coreaudio

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
)

// The values made once in this package are not package-level sync.OnceValue
// variables, whose closures an init makes: that would link the driver into
// every app that imports package audio, through kit, also one that plays
// nothing. A function reads each, with a sync.Once.

// sels are the selectors of the privacy checks.
func sels() *selectors {
	privacySels.once.Do(func() {
		s := &privacySels.selectors
		s.authorization = darwin.Sel("authorizationStatusForMediaType:")
		s.requestAccess = darwin.Sel("requestAccessForMediaType:completionHandler:")
		s.mainBundle = darwin.Sel("mainBundle")
		s.bundlePath = darwin.Sel("bundlePath")
		s.bundleWithPath = darwin.Sel("bundleWithPath:")
		s.infoKey = darwin.Sel("objectForInfoDictionaryKey:")
	})
	return &privacySels.selectors
}

type selectors struct {
	authorization, requestAccess, mainBundle, bundlePath, bundleWithPath, infoKey darwin.SEL
}

var privacySels struct {
	once sync.Once
	selectors
}

// avFoundation opens AVFoundation, which only a capture needs, and returns
// AVMediaTypeAudio (AVMediaFormat.h).
func avFoundation() (mediaType darwin.ID, err error) {
	avf.once.Do(func() { avf.mediaType, avf.err = openAVFoundation() })
	return avf.mediaType, avf.err
}

var avf struct {
	once      sync.Once
	mediaType darwin.ID
	err       error
}

func openAVFoundation() (mediaType darwin.ID, err error) {
	lib, err := purego.Dlopen("/System/Library/Frameworks/AVFoundation.framework/AVFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return 0, err
	}
	p, err := purego.Dlsym(lib, "AVMediaTypeAudio")
	if err != nil {
		return 0, err
	}
	// p is the address of a C global; the double indirection keeps vet's
	// unsafeptr check quiet.
	mediaType = darwin.ID(*(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p))))
	if mediaType == 0 || darwin.GetClass("AVCaptureDevice") == 0 {
		return 0, fmt.Errorf("AVFoundation has no AVCaptureDevice")
	}
	return mediaType, nil
}

func (toolbox) askMicrophone() error {
	mediaType, err := avFoundation()
	if err != nil {
		return fmt.Errorf("asking for the microphone: %w", err)
	}
	return askMicrophone(&macPrivacy{mediaType})
}

// macPrivacy asks TCC, through AVCaptureDevice (AVCaptureDevice.h, "Managing
// Access").
type macPrivacy struct{ mediaType darwin.ID }

func (p *macPrivacy) status() int {
	defer pool()()
	return darwin.SendInt(darwin.ID(darwin.GetClass("AVCaptureDevice")), sels().authorization, p.mediaType)
}

func (p *macPrivacy) ask() bool {
	answer := make(chan bool, 1)
	// The handler runs on a queue of the system's.
	block := darwin.NewBlock(func(_ darwin.Block, granted bool) { answer <- granted })
	end := pool()
	darwin.SendClass(darwin.GetClass("AVCaptureDevice"), sels().requestAccess, p.mediaType, block)
	end()
	block.Release() // the method copied it
	return <-answer
}

func mainBundle() darwin.ID {
	return darwin.SendClass(darwin.GetClass("NSBundle"), sels().mainBundle)
}

func infoText(bundle darwin.ID) string {
	if bundle == 0 {
		return ""
	}
	return darwin.GoString(darwin.Send(bundle, sels().infoKey, darwin.AutoString(micUsage)))
}

func (p *macPrivacy) bundled() bool {
	defer pool()()
	b := mainBundle()
	return b != 0 && strings.HasSuffix(darwin.GoString(darwin.Send(b, sels().bundlePath)), ".app")
}

func (p *macPrivacy) usage() string {
	defer pool()()
	return infoText(mainBundle())
}

func (p *macPrivacy) responsible() (app, usage string, other, ok bool) {
	if responsiblePid == nil {
		return "", "", false, false
	}
	pid := responsiblePid(int32(os.Getpid()))
	if pid <= 0 {
		return "", "", false, false
	}
	if int(pid) == os.Getpid() {
		return "", "", false, true
	}
	buf := make([]byte, 4*1024) // PROC_PIDPATHINFO_MAXSIZE (libproc.h)
	n := procPidPath(pid, &buf[0], uint32(len(buf)))
	if n <= 0 {
		return "", "", true, true
	}
	if app = appOf(string(buf[:n])); app == "" {
		return "", "", true, true
	}
	defer pool()()
	return app, infoText(darwin.SendClass(darwin.GetClass("NSBundle"), sels().bundleWithPath, darwin.AutoString(app))), true, true
}
