//go:build !telacpu && windows && (amd64 || arm64)

package gpu

import "github.com/kuronosu/tela/internal/vk"

// surfaceFollowsFrame: the images have the size of the window's client area
// and its transform, and are made again when the surface says so.
const surfaceFollowsFrame = false

// suboptimal is the status of VK_SUBOPTIMAL_KHR.
const suboptimal = SwapchainSuboptimal

func createSurface(inst *vk.Instance, w NativeWindow) (vk.SurfaceKHR, error) {
	return inst.CreateWin32SurfaceKHR(&vk.Win32SurfaceCreateInfoKHR{
		SType:     vk.StructureTypeWin32SurfaceCreateInfoKHR,
		Hinstance: w.Instance,
		Hwnd:      w.Window,
	})
}
