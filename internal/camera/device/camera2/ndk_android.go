//go:build android && cgobindings

package camera2

import "C"

import (
	"runtime/cgo"
	"unsafe"
)

// camera/NdkCamera*.h, of API 24. The library is opened when an app first asks
// for a camera, and no program is linked with it. An int32 is a
// camera_status_t, 0 for success.

//cgo:dynload cameraLib
//cgo:func cameraLib.managerCreate ACameraManager_create
//cgo:func cameraLib.idList ACameraManager_getCameraIdList
//cgo:func cameraLib.deleteIDList ACameraManager_deleteCameraIdList
//cgo:func cameraLib.characteristics ACameraManager_getCameraCharacteristics
//cgo:func cameraLib.registerAvailability ACameraManager_registerAvailabilityCallback
//cgo:func cameraLib.openCamera ACameraManager_openCamera
//cgo:func cameraLib.metadataEntry ACameraMetadata_getConstEntry
//cgo:func cameraLib.metadataFree ACameraMetadata_free
//cgo:func cameraLib.deviceClose ACameraDevice_close
//cgo:func cameraLib.createRequest ACameraDevice_createCaptureRequest
//cgo:func cameraLib.createSession ACameraDevice_createCaptureSession
//cgo:func cameraLib.containerCreate ACaptureSessionOutputContainer_create
//cgo:func cameraLib.containerFree ACaptureSessionOutputContainer_free
//cgo:func cameraLib.containerAdd ACaptureSessionOutputContainer_add
//cgo:func cameraLib.outputCreate ACaptureSessionOutput_create
//cgo:func cameraLib.outputFree ACaptureSessionOutput_free
//cgo:func cameraLib.targetCreate ACameraOutputTarget_create
//cgo:func cameraLib.targetFree ACameraOutputTarget_free
//cgo:func cameraLib.requestAddTarget ACaptureRequest_addTarget
//cgo:func cameraLib.requestSetU8 ACaptureRequest_setEntry_u8
//cgo:func cameraLib.requestSetI32 ACaptureRequest_setEntry_i32
//cgo:func cameraLib.requestFree ACaptureRequest_free
//cgo:func cameraLib.sessionRepeat ACameraCaptureSession_setRepeatingRequest
//cgo:func cameraLib.sessionClose ACameraCaptureSession_close

type cameraLib struct{ cgo.Library }

func (*cameraLib) managerCreate() unsafe.Pointer
func (*cameraLib) idList(manager, out unsafe.Pointer) int32
func (*cameraLib) deleteIDList(list unsafe.Pointer)
func (*cameraLib) characteristics(manager, id, out unsafe.Pointer) int32
func (*cameraLib) registerAvailability(manager, callbacks unsafe.Pointer) int32
func (*cameraLib) openCamera(manager, id, callbacks, out unsafe.Pointer) int32
func (*cameraLib) metadataEntry(metadata unsafe.Pointer, tag uint32, out unsafe.Pointer) int32
func (*cameraLib) metadataFree(metadata unsafe.Pointer)
func (*cameraLib) deviceClose(device unsafe.Pointer) int32
func (*cameraLib) createRequest(device unsafe.Pointer, template int32, out unsafe.Pointer) int32
func (*cameraLib) createSession(device, container, callbacks, out unsafe.Pointer) int32
func (*cameraLib) containerCreate(out unsafe.Pointer) int32
func (*cameraLib) containerFree(container unsafe.Pointer)
func (*cameraLib) containerAdd(container, output unsafe.Pointer) int32
func (*cameraLib) outputCreate(window, out unsafe.Pointer) int32
func (*cameraLib) outputFree(output unsafe.Pointer)
func (*cameraLib) targetCreate(window, out unsafe.Pointer) int32
func (*cameraLib) targetFree(target unsafe.Pointer)
func (*cameraLib) requestAddTarget(request, target unsafe.Pointer) int32
func (*cameraLib) requestSetU8(request unsafe.Pointer, tag, count uint32, data unsafe.Pointer) int32
func (*cameraLib) requestSetI32(request unsafe.Pointer, tag, count uint32, data unsafe.Pointer) int32
func (*cameraLib) requestFree(request unsafe.Pointer)
func (*cameraLib) sessionRepeat(session, callbacks unsafe.Pointer, n int32, requests, sequence unsafe.Pointer) int32
func (*cameraLib) sessionClose(session unsafe.Pointer)

// media/NdkImageReader.h and NdkImage.h, of API 24. An int32 is a
// media_status_t, 0 for success.

//cgo:func readerNew C.AImageReader_new "libmediandk.so"
//cgo:func readerDelete C.AImageReader_delete "libmediandk.so"
//cgo:func readerWindow C.AImageReader_getWindow "libmediandk.so"
//cgo:func readerLatest C.AImageReader_acquireLatestImage "libmediandk.so"
//cgo:func readerListen C.AImageReader_setImageListener "libmediandk.so"
//cgo:func imageDelete C.AImage_delete "libmediandk.so"
//cgo:func imageCrop C.AImage_getCropRect "libmediandk.so"
//cgo:func imagePixelStride C.AImage_getPlanePixelStride "libmediandk.so"
//cgo:func imageRowStride C.AImage_getPlaneRowStride "libmediandk.so"
//cgo:func imageData C.AImage_getPlaneData "libmediandk.so"

func readerNew(width, height, format, images int32, out unsafe.Pointer) int32
func readerDelete(reader unsafe.Pointer)
func readerWindow(reader, out unsafe.Pointer) int32
func readerLatest(reader, out unsafe.Pointer) int32
func readerListen(reader, listener unsafe.Pointer) int32
func imageDelete(image unsafe.Pointer)
func imageCrop(image, out unsafe.Pointer) int32
func imagePixelStride(image unsafe.Pointer, plane int32, out unsafe.Pointer) int32
func imageRowStride(image unsafe.Pointer, plane int32, out unsafe.Pointer) int32
func imageData(image unsafe.Pointer, plane int32, data, size unsafe.Pointer) int32

// spaceLib is what Android 14 (API 34) added.
//
//cgo:dynload spaceLib
//cgo:func spaceLib.imageSpace AImage_getDataSpace
type spaceLib struct{ cgo.Library }

func (*spaceLib) imageSpace(image, out unsafe.Pointer) int32

// The numbers of the headers.
const (
	formatYUV = 0x23 // AIMAGE_FORMAT_YUV_420_888

	tagRateRange      = 1<<16 + 5  // ACAMERA_CONTROL_AE_TARGET_FPS_RANGE
	tagFocus          = 1<<16 + 7  // ACAMERA_CONTROL_AF_MODE
	tagRateRanges     = 1<<16 + 20 // ACAMERA_CONTROL_AE_AVAILABLE_TARGET_FPS_RANGES
	tagFocusModes     = 1<<16 + 23 // ACAMERA_CONTROL_AF_AVAILABLE_MODES
	tagFacing         = 8<<16 + 5  // ACAMERA_LENS_FACING
	tagCapabilities   = 12<<16 + 12
	tagSizes          = 13<<16 + 10 // ACAMERA_SCALER_AVAILABLE_STREAM_CONFIGURATIONS
	tagFrameDurations = 13<<16 + 11 // ACAMERA_SCALER_AVAILABLE_MIN_FRAME_DURATIONS
	tagOrientation    = 14<<16 + 14 // ACAMERA_SENSOR_ORIENTATION

	facingFront, facingBack = 0, 1
	backwardCompatible      = 0 // the capability of a camera for pictures
	continuousVideo         = 3 // ACAMERA_CONTROL_AF_MODE_CONTINUOUS_VIDEO
	templateRecord          = 3 // TEMPLATE_RECORD: a steady rate
)

// idList is an ACameraIdList.
type idList struct {
	n   int32
	ids unsafe.Pointer // const char**
}

// entry is an ACameraMetadata_const_entry.
type entry struct {
	tag   uint32
	kind  uint8
	count uint32
	data  unsafe.Pointer
}

// callbacks is any of the structs of callbacks: a context and functions. The
// system copies them whole, and those of later versions are longer: what is
// not set must be 0.
type callbacks struct {
	context uintptr // not a pointer: a number of ours
	f       [7]unsafe.Pointer
}

// What the system calls, on threads of its own. The context is the number of a
// camera.

//export telaCameraImage
func telaCameraImage(context uintptr, reader unsafe.Pointer) {
	if c := running(context); c != nil {
		c.image(reader)
	}
}

//export telaCameraGone
func telaCameraGone(context uintptr, _ unsafe.Pointer) {
	if c := running(context); c != nil {
		c.feed.Lost(failure(errorInUse)) // another app has it now
	}
}

//export telaCameraError
func telaCameraError(context uintptr, _ unsafe.Pointer, code int32) {
	if c := running(context); c != nil {
		c.feed.Lost(failure(code))
	}
}

//export telaCameraSession
func telaCameraSession(uintptr, unsafe.Pointer) {}

//export telaCameraList
func telaCameraList(uintptr, unsafe.Pointer) {
	if d := theDriver.Load(); d != nil {
		go d.Changed()
	}
}

func onImage(id uintptr) *callbacks {
	return &callbacks{context: id, f: [7]unsafe.Pointer{unsafe.Pointer(C.telaCameraImage)}}
}

func onDevice(id uintptr) *callbacks {
	return &callbacks{context: id, f: [7]unsafe.Pointer{unsafe.Pointer(C.telaCameraGone), unsafe.Pointer(C.telaCameraError)}}
}

func onSession() *callbacks {
	f := unsafe.Pointer(C.telaCameraSession)
	return &callbacks{f: [7]unsafe.Pointer{f, f, f}}
}

func onList() *callbacks {
	f := unsafe.Pointer(C.telaCameraList)
	return &callbacks{f: [7]unsafe.Pointer{f, f}}
}

// text is a C string, which has to be kept alive until C returns: its functions
// copy what they keep.
func text(s string) unsafe.Pointer { return unsafe.Pointer(&append([]byte(s), 0)[0]) }

func goText(p unsafe.Pointer) string {
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(p), n))
}
