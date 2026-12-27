// Package camera shows what a camera sees and takes photos of it.
//
//	func Scanner() tela.Node {
//	    cam := camera.UseCamera(camera.Facing(camera.Back))
//	    if err := cam.Err.Get(); err != nil {
//	        return h.Div(h.Text(err.Error()), h.Button(h.OnClick(cam.Open), h.Text("Try again")))
//	    }
//	    return h.Div(h.Class("flex flex-col gap-2"),
//	        cam.View(h.Class("w-full rounded-lg bg-black"), h.AriaLabel("Camera")),
//	        h.Button(h.OnClick(func() {
//	            if data, err := cam.JPEG(85); err == nil {
//	                save(data)
//	            }
//	        }), h.Text("Take a photo")))
//	}
//
// # When it is on
//
// The camera is on, with its light, and the user is asked for the permission, from
// the moment a component with [UseCamera] is mounted, or [Camera.Open] is called,
// until it unmounts or [Camera.Close] is called. So mount it when the user asks
// for the camera, not with the app: a user who is asked without knowing why says
// no, and a browser remembers it. Listing the cameras asks for nothing.
//
// # Where it works
//
// On Linux, with the cameras that the kernel has as /dev/video*, which are those of
// USB and of most laptops, and those that PipeWire has from libcamera, on Windows, on
// macOS, where it was never tried on a real Mac, on phones, which are experimental, and
// in a browser, on a secure page (https, or localhost).
//
// Linux asks the user for nothing, but in a Flatpak, where its portal does. Windows
// has privacy settings that may refuse the camera: Err is [ErrPermission] and says
// where they are. macOS and phones ask, with the text of Services.Camera in the
// [tela.App], or on a Mac in the name of the terminal that started the program.
// Without a text Err is [ErrPermission] and says what to do.
// On Windows Tela does not know which side a camera looks at, and on Linux it knows
// only that of libcamera's, so [Facing] takes any if none is known to look there.
//
// A phone gives the camera to the app that is on the screen. When the app goes to the
// background the camera goes off, and when it comes back the camera opens by itself, as a
// browser's does for a page that comes back. Its pictures are upright on the screen as it
// is held: Width and Height change when it is turned.
//
// The pictures go through the path of a video's frames (Texture.SubmitYUV). On
// the desktop another thread converts them, beside the app: 1280x720 as most cameras
// give it at 30 a second, MJPEG, takes about 10 ms each on Linux, and 5 on Windows. In a
// browser each is copied on the page's one thread, between the app's frames: the newest
// is taken when the last one is done, the others are dropped and none waits. At 1280x720
// each takes about 8 ms of that thread when WebGPU draws the app, and about 26 ms when
// the CPU does, which at 30 a second leaves little for the rest: ask for less there with
// [Size], as 640x480, which takes 12 ms, or with [FrameRate].
//
// # Testing
//
// telatest mounts the app with fake cameras: App.Camera gives them a picture,
// refuses the permission and unplugs them.
package camera
