package mf

import (
	"cmp"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/kuronosu/tela/internal/camera/device"
	"github.com/kuronosu/tela/internal/mfapi"
)

// Get returns the driver of the computer. It loads and opens nothing.
var Get = sync.OnceValue(func() *Driver { return newDriver(computer{}) })

// computer is the system of the computer.
type computer struct{}

var (
	mfdll       = windows.NewLazySystemDLL("mf.dll")
	mfreadwrite = windows.NewLazySystemDLL("mfreadwrite.dll")
	cfgmgr32    = windows.NewLazySystemDLL("cfgmgr32.dll")

	procMFEnumDeviceSources                 = mfdll.NewProc("MFEnumDeviceSources")
	procMFCreateSourceReaderFromMediaSource = mfreadwrite.NewProc("MFCreateSourceReaderFromMediaSource")
	procCMRegisterNotification              = cfgmgr32.NewProc("CM_Register_Notification")
	procCMUnregisterNotification            = cfgmgr32.NewProc("CM_Unregister_Notification")
)

const activateObject = 33 // of IMFActivate

var (
	attrSourceType   = mfapi.GUID{Data1: 0xc60ac5fe, Data2: 0x252a, Data3: 0x478f, Data4: [8]byte{0xa0, 0xef, 0xbc, 0x8f, 0xa5, 0xf7, 0xca, 0xd3}} // MF_DEVSOURCE_ATTRIBUTE_SOURCE_TYPE
	attrFriendlyName = mfapi.GUID{Data1: 0x60d0e559, Data2: 0x52f8, Data3: 0x4fa2, Data4: [8]byte{0xbb, 0xce, 0xac, 0xdb, 0x34, 0xa8, 0xec, 0x01}}
	attrSymbolicLink = mfapi.GUID{Data1: 0x58f0aad8, Data2: 0x22bf, Data3: 0x4f8a, Data4: [8]byte{0xbb, 0x3d, 0xd2, 0xc4, 0x97, 0x8c, 0x6e, 0x2f}}
	sourceVideo      = mfapi.GUID{Data1: 0x8ac3587a, Data2: 0x4ae7, Data3: 0x42d8, Data4: [8]byte{0x99, 0xe0, 0x0a, 0x60, 0x13, 0xee, 0xf9, 0x0f}} // MF_DEVSOURCE_ATTRIBUTE_SOURCE_TYPE_VIDCAP_GUID

	iidIMFMediaSource = mfapi.GUID{Data1: 0x279a808d, Data2: 0xaec7, Data3: 0x40c8, Data4: [8]byte{0x9c, 0x6b, 0xa6, 0xb4, 0x92, 0xc7, 0x8a, 0x66}}
)

// each calls f for each camera until it returns false. Media Foundation has been
// started.
func each(f func(info device.Info, activate mfapi.Attributes) bool) error {
	a, err := mfapi.NewAttributes()
	if err != nil {
		return err
	}
	defer a.Release()
	if err := a.SetGUID(&attrSourceType, &sourceVideo); err != nil {
		return err
	}
	var list *mfapi.Attributes
	var n uint32
	r, _, _ := procMFEnumDeviceSources.Call(uintptr(a.Object), uintptr(unsafe.Pointer(&list)), uintptr(unsafe.Pointer(&n)))
	if err := mfapi.HRESULT(r).Check("MFEnumDeviceSources"); err != nil {
		return err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(list))
	more := true
	for _, c := range unsafe.Slice(list, n) {
		if more {
			// The symbolic link of the device is the same after a restart. It has the
			// model, and a number that Windows makes of the port, or of the serial
			// number where the camera has one: without one, another port makes another.
			info := device.Info{ID: c.String(&attrSymbolicLink), Name: cmp.Or(c.String(&attrFriendlyName), "Camera")}
			more = f(info, c)
		}
		c.Release()
	}
	return nil
}

func (computer) cameras() (list []device.Info, err error) {
	if err := mfapi.Start(procMFEnumDeviceSources); err != nil {
		return nil, err
	}
	err = each(func(info device.Info, _ mfapi.Attributes) bool {
		list = append(list, info)
		return true
	})
	return list, err
}

func (computer) open(id string) (source, error) {
	if err := mfapi.Start(procMFEnumDeviceSources, procMFCreateSourceReaderFromMediaSource); err != nil {
		return nil, err
	}
	var media mfapi.Object
	failed := error(device.ErrNoCamera)
	err := each(func(info device.Info, activate mfapi.Attributes) bool {
		if info.ID != id {
			return true
		}
		failed = activate.Call(activateObject, uintptr(unsafe.Pointer(&iidIMFMediaSource)), uintptr(unsafe.Pointer(&media))).Check("IMFActivate::ActivateObject")
		return false
	})
	if err = cmp.Or(err, failed); err != nil {
		return nil, err
	}
	return newReader(media)
}

// ---- The cameras that come and go ----

// notifyFilter is a CM_NOTIFY_FILTER of the interfaces of a class.
type notifyFilter struct {
	size, flags, kind, reserved uint32
	class                       mfapi.GUID
	_                           [400 - 16]byte // the longest of its union, the ID of a device
}

// The classes of the interfaces of cameras: the first is of all drivers that
// capture, and the second also of the virtual cameras of Windows 11.
var cameraClasses = [...]mfapi.GUID{
	{Data1: 0x65e8773d, Data2: 0x8f56, Data3: 0x11d0, Data4: [8]byte{0xa3, 0xb9, 0x00, 0xa0, 0xc9, 0x22, 0x31, 0x96}}, // KSCATEGORY_CAPTURE
	{Data1: 0xe5323777, Data2: 0xf976, Data3: 0x4f5b, Data4: [8]byte{0x9b, 0x55, 0xb9, 0x46, 0x99, 0xc4, 0x6e, 0x44}}, // KSCATEGORY_VIDEO_CAMERA
}

var watches struct {
	sync.Mutex
	last uintptr
	all  map[uintptr]func()
}

// onNotify is the PCM_NOTIFY_CALLBACK of every watch, whose number is context.
// Windows has a limited number of callbacks for Go, and they are not freed.
var onNotify = sync.OnceValue(func() uintptr {
	return syscall.NewCallback(func(notification, context, action, data, size uintptr) uintptr {
		watches.Lock()
		changed := watches.all[context]
		watches.Unlock()
		// CM_Unregister_Notification waits for this to return, and changed may be
		// what calls it, or wait for who does.
		if arrivalOrRemoval := uint32(action) <= 1; arrivalOrRemoval && changed != nil {
			go changed()
		}
		return 0
	})
})

func (computer) watch(changed func()) (stop func()) {
	if procCMRegisterNotification.Find() != nil {
		return nil
	}
	watches.Lock()
	watches.last++
	id := watches.last
	if watches.all == nil {
		watches.all = map[uintptr]func(){}
	}
	watches.all[id] = changed
	watches.Unlock()
	var handles []uintptr
	for _, class := range cameraClasses {
		f := notifyFilter{class: class}
		f.size = uint32(unsafe.Sizeof(f))
		var h uintptr
		if r, _, _ := procCMRegisterNotification.Call(uintptr(unsafe.Pointer(&f)), id, onNotify(), uintptr(unsafe.Pointer(&h))); r == 0 {
			handles = append(handles, h)
		}
	}
	stop = func() {
		watches.Lock()
		delete(watches.all, id)
		watches.Unlock()
		for _, h := range handles {
			procCMUnregisterNotification.Call(h)
		}
	}
	if len(handles) == 0 {
		stop()
		return nil
	}
	return stop
}
