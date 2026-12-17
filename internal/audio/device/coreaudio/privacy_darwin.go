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

var (
	selAuthorization  = sync.OnceValue(func() darwin.SEL { return darwin.Sel("authorizationStatusForMediaType:") })
	selRequestAccess  = sync.OnceValue(func() darwin.SEL { return darwin.Sel("requestAccessForMediaType:completionHandler:") })
	selMainBundle     = sync.OnceValue(func() darwin.SEL { return darwin.Sel("mainBundle") })
	selBundlePath     = sync.OnceValue(func() darwin.SEL { return darwin.Sel("bundlePath") })
	selBundleWithPath = sync.OnceValue(func() darwin.SEL { return darwin.Sel("bundleWithPath:") })
	selInfoKey        = sync.OnceValue(func() darwin.SEL { return darwin.Sel("objectForInfoDictionaryKey:") })
)

// avFoundation opens AVFoundation, which only a capture needs, and returns
// AVMediaTypeAudio (AVMediaFormat.h).
var avFoundation = sync.OnceValues(func() (mediaType darwin.ID, err error) {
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
})

func (mac) askMicrophone() error {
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
	return darwin.SendInt(darwin.ID(darwin.GetClass("AVCaptureDevice")), selAuthorization(), p.mediaType)
}

func (p *macPrivacy) ask() bool {
	answer := make(chan bool, 1)
	// The handler runs on a queue of the system's.
	block := darwin.NewBlock(func(_ darwin.Block, granted bool) { answer <- granted })
	end := pool()
	darwin.SendClass(darwin.GetClass("AVCaptureDevice"), selRequestAccess(), p.mediaType, block)
	end()
	block.Release() // the method copied it
	return <-answer
}

func mainBundle() darwin.ID {
	return darwin.SendClass(darwin.GetClass("NSBundle"), selMainBundle())
}

func infoText(bundle darwin.ID) string {
	if bundle == 0 {
		return ""
	}
	return darwin.GoString(darwin.Send(bundle, selInfoKey(), darwin.AutoString(micUsage)))
}

func (p *macPrivacy) bundled() bool {
	defer pool()()
	b := mainBundle()
	return b != 0 && strings.HasSuffix(darwin.GoString(darwin.Send(b, selBundlePath())), ".app")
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
	return app, infoText(darwin.SendClass(darwin.GetClass("NSBundle"), selBundleWithPath(), darwin.AutoString(app))), true, true
}
