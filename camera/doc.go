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
// In a browser, on a secure page (https, or localhost), and on phones, which are
// experimental. The desktop has no camera driver: there Err is [ErrUnsupported],
// and [Devices] returns it.
//
// A phone gives the camera to the app that is on the screen. When the app goes to
// the background the camera goes off, and when it comes back the camera opens by
// itself, as a browser's does for a page that comes back. Its pictures are
// upright on the screen as it is held: Width and Height change when it is turned.
// An app that was built without the text of the question (iOS) or the permission
// (Android) gets [ErrPermission], and nobody is asked.
//
// The pictures go through the path of a video's frames (Texture.SubmitYUV). In a
// browser each is copied on the page's one thread, between the app's frames: the
// newest is taken when the last one is done, the others are dropped and none waits.
// At 1280x720 each takes about 8 ms of that thread when WebGPU draws the app, and
// about 26 ms when the CPU does, which at 30 a second leaves little for the
// rest: ask for less there with [Size], as 640x480, which takes 12 ms, or with
// [FrameRate].
//
// # Testing
//
// telatest mounts the app with fake cameras: App.Camera gives them a picture,
// refuses the permission and unplugs them.
package camera
