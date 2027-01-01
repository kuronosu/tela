//go:build !telacpu && (amd64 || arm64)

package vk

import (
	"fmt"
	"runtime"

	"github.com/ebitengine/purego"
)

// libraryNames are the names the Vulkan loader is installed under: the
// versioned one of every distribution, then the development symlink, which
// is the name Android's has.
var libraryNames = []string{"libvulkan.so.1", "libvulkan.so"}

// openLibrary opens the Vulkan loader and returns the address of
// vkGetInstanceProcAddr.
func openLibrary() (uintptr, error) {
	if runtime.GOOS == "android" {
		return openLibraryNamed(libraryNames[1:])
	}
	return openLibraryNamed(libraryNames)
}

// openLibraryNamed opens the first of the libraries that exists and
// returns the address of its vkGetInstanceProcAddr.
func openLibraryNamed(names []string) (uintptr, error) {
	// dlerror keeps its text for the thread that failed, and purego asks for it
	// in a second call: on another thread it would be empty.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var lib uintptr
	var firstErr error
	for _, name := range names {
		h, err := purego.Dlopen(name, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err == nil {
			lib = h
			break
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if lib == 0 {
		return 0, fmt.Errorf("vk: opening the Vulkan loader: %w", firstErr)
	}
	addr, err := purego.Dlsym(lib, "vkGetInstanceProcAddr")
	if err != nil {
		return 0, fmt.Errorf("vk: the Vulkan loader has no vkGetInstanceProcAddr: %w", err)
	}
	return addr, nil
}
