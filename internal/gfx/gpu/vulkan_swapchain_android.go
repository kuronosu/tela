//go:build !telacpu

package gpu

import "github.com/kuronosu/tela/internal/vk"

// surfaceFollowsFrame: the images have the size of the frame and no
// transform, whatever the surface says of itself.
//
// The Activity tells the window's size, and the frames follow it; the
// surface's own extent is the size of the last buffer queued, so after a
// resize it stays at the old one until something of the new size is
// presented. Images of another size are scaled, for the frame it takes.
//
// Turned from the way its display was built, a phone's surface has a
// rotation as its current transform, and calls every present of images
// without it suboptimal: the system has to turn them, which costs the GPU a
// pass where the display's hardware cannot. A copy does not rotate, and
// made again the swapchain would be the same: see suboptimal.
//
// perf: drawing the frame rotated (pre-rotation) saves that pass.
const surfaceFollowsFrame = true

// suboptimal is the status of VK_SUBOPTIMAL_KHR: as good as it gets.
const suboptimal = SwapchainOK

func createSurface(inst *vk.Instance, w NativeWindow) (vk.SurfaceKHR, error) {
	return inst.CreateAndroidSurfaceKHR(&vk.AndroidSurfaceCreateInfoKHR{
		SType:  vk.StructureTypeAndroidSurfaceCreateInfoKHR,
		Window: w.Window,
	})
}
