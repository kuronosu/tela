package privacy

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"

	"github.com/kuronosu/tela/internal/darwin"
)

// Ask waits until the program may use the service: it asks the user, if nobody did.
// The error may be a [Refusal].
func (s Service) Ask() error {
	m, err := s.mac()
	if err != nil {
		return err
	}
	return s.ask(m)
}

// Status is the AVAuthorizationStatus, without asking the user.
func (s Service) Status() (int, error) {
	m, err := s.mac()
	if err != nil {
		return 0, err
	}
	return m.status(), nil
}

// What is made once here is not a package-level sync.OnceValue variable, whose closure
// an init makes: that would link the package into every app that imports package
// audio, through kit, also one that records nothing.
var loaded struct {
	once sync.Once
	err  error
	avf  uintptr // AVFoundation

	authorization, requestAccess, mainBundle, bundlePath, bundleWithPath, infoKey darwin.SEL

	// procPidPath is proc_pidpath (libproc.h). responsiblePid is the process that TCC
	// holds responsible for another one: it is private, of libquarantine in
	// libSystem, and nil where it is not.
	procPidPath    func(pid int32, buf *byte, size uint32) int32
	responsiblePid func(pid int32) int32
}

func load() error {
	l := &loaded
	l.once.Do(func() {
		if l.err = darwin.Load(); l.err != nil {
			return
		}
		defer func() { // purego panics when a symbol is missing
			if r := recover(); r != nil {
				l.err = fmt.Errorf("%v", r)
			}
		}()
		open := func(path string) uintptr {
			lib, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
			if err != nil {
				panic(err)
			}
			return lib
		}
		l.avf = open("/System/Library/Frameworks/AVFoundation.framework/AVFoundation")
		if darwin.GetClass("AVCaptureDevice") == 0 {
			panic("AVFoundation has no AVCaptureDevice")
		}
		l.authorization = darwin.Sel("authorizationStatusForMediaType:")
		l.requestAccess = darwin.Sel("requestAccessForMediaType:completionHandler:")
		l.mainBundle = darwin.Sel("mainBundle")
		l.bundlePath = darwin.Sel("bundlePath")
		l.bundleWithPath = darwin.Sel("bundleWithPath:")
		l.infoKey = darwin.Sel("objectForInfoDictionaryKey:")
		libSystem := open("/usr/lib/libSystem.B.dylib")
		purego.RegisterLibFunc(&l.procPidPath, libSystem, "proc_pidpath")
		if p, err := purego.Dlsym(libSystem, "responsibility_get_pid_responsible_for_pid"); err == nil && p != 0 {
			purego.RegisterFunc(&l.responsiblePid, p)
		}
	})
	return l.err
}

// mac asks TCC, through AVCaptureDevice (AVCaptureDevice.h, "Managing Access").
type mac struct {
	service Service
	media   darwin.ID // its AVMediaType
}

func (s Service) mac() (*mac, error) {
	if err := load(); err != nil {
		return nil, fmt.Errorf("asking for the %s: %w", strings.ToLower(s.Name), err)
	}
	p, err := purego.Dlsym(loaded.avf, s.media)
	if err != nil {
		return nil, err
	}
	// p is the address of a C global; the double indirection keeps vet's
	// unsafeptr check quiet.
	media := darwin.ID(*(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&p))))
	if media == 0 {
		return nil, fmt.Errorf("AVFoundation has no value for %s", s.media)
	}
	return &mac{s, media}, nil
}

// pool opens an autorelease pool and returns what ends it, on the same thread.
func pool() func() {
	runtime.LockOSThread()
	p := darwin.PoolPush()
	return func() {
		darwin.PoolPop(p)
		runtime.UnlockOSThread()
	}
}

func (m *mac) status() int {
	defer pool()()
	return darwin.SendInt(darwin.ID(darwin.GetClass("AVCaptureDevice")), loaded.authorization, m.media)
}

func (m *mac) ask() bool {
	answer := make(chan bool, 1)
	// The handler runs on a queue of the system's.
	block := darwin.NewBlock(func(_ darwin.Block, granted bool) { answer <- granted })
	end := pool()
	darwin.SendClass(darwin.GetClass("AVCaptureDevice"), loaded.requestAccess, m.media, block)
	end()
	block.Release() // the method copied it
	return <-answer
}

func mainBundle() darwin.ID {
	return darwin.SendClass(darwin.GetClass("NSBundle"), loaded.mainBundle)
}

func (m *mac) textOf(bundle darwin.ID) string {
	if bundle == 0 {
		return ""
	}
	return darwin.GoString(darwin.Send(bundle, loaded.infoKey, darwin.AutoString(m.service.Usage)))
}

func (m *mac) bundled() bool {
	defer pool()()
	b := mainBundle()
	return b != 0 && strings.HasSuffix(darwin.GoString(darwin.Send(b, loaded.bundlePath)), ".app")
}

func (m *mac) usage() string {
	defer pool()()
	return m.textOf(mainBundle())
}

func (m *mac) responsible() (app, usage string, other, ok bool) {
	if loaded.responsiblePid == nil {
		return "", "", false, false
	}
	pid := loaded.responsiblePid(int32(os.Getpid()))
	if pid <= 0 {
		return "", "", false, false
	}
	if int(pid) == os.Getpid() {
		return "", "", false, true
	}
	buf := make([]byte, 4*1024) // PROC_PIDPATHINFO_MAXSIZE (libproc.h)
	n := loaded.procPidPath(pid, &buf[0], uint32(len(buf)))
	if n <= 0 {
		return "", "", true, true
	}
	if app = appOf(string(buf[:n])); app == "" {
		return "", "", true, true
	}
	defer pool()()
	return app, m.textOf(darwin.SendClass(darwin.GetClass("NSBundle"), loaded.bundleWithPath, darwin.AutoString(app))), true, true
}
