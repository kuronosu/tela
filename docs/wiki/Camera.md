# Camera

[Package `camera`](https://pkg.go.dev/github.com/kuronosu/tela/camera) shows what
a camera sees, takes photos and gives the pictures to the app. It works on Linux,
Windows and macOS, and in a browser. On macOS it was never tried on a real Mac.

```go
import "github.com/kuronosu/tela/camera"

func Scanner() tela.Node {
	cam := camera.UseCamera(camera.Facing(camera.Back))
	if err := cam.Err.Get(); err != nil {
		return Div(Text(err.Error()), Button(OnClick(cam.Open), Text("Try again")))
	}
	return Div(Class("flex flex-col gap-2"),
		cam.View(Class("w-full rounded-lg bg-black"), AriaLabel("Camera")),
		Button(OnClick(func() {
			if data, err := cam.JPEG(85); err == nil {
				save(data)
			}
		}), Text("Take a photo")))
}
```

## When it is on

The camera is on, with its light, from the moment a component with `UseCamera` is
mounted until it unmounts, so show that component when the user asks for the
camera. `cam.Close()` turns it off before that, and returns once it is off;
`cam.Open()` turns it on again. `camera.StartClosed()` waits for the first `Open`. When the user leaves the page the
light goes out too. In a browser's hidden tab the camera stays on, and gives no
pictures until the tab is seen.

`Live`, `Waiting` (the user has not answered, or the camera starts), `Device`,
`Width`, `Height` and `Err` are [`tela.Value`](Hooks#observable-values-usevalue)
fields that only the camera sets.

## Which camera, and what picture

| Option | |
|---|---|
| `Facing(camera.Front)`, `Facing(camera.Back)` | The camera on that side, if there is one. Tela does not know the side on Windows, nor of a USB camera, nor on Linux but [of libcamera's](#on-linux): then any |
| `DeviceID(id)` | One of `camera.UseDevices()`, and no other |
| `Size(w, h)`, `FrameRate(fps)` | Wishes: 1280 by 720 and 30 without them; the camera gives the nearest |
| `Mirror(true)` | `View` shows it as a mirror, as people expect of a front camera. Photos and frames are never mirrored |
| `OnFrame(f)`, `OnError(f)` | Below |

Another value in a later build opens the camera again. `camera.UseDevices()` lists the
cameras without asking for the permission; until the user gave it once, a browser
leaves their names and IDs empty.

`cam.View(props...)` is an `h.Texture` with the ratio of the picture and
`object-contain`, as a [video](Video#the-picture)'s: give it one size, or
`object-cover` and two.

To show one camera in several places, or in a component and the ones inside it, call
`UseCamera` once and give them `cam`: each may have its `View`. A second `UseCamera` of the
same camera works in a browser, but not on Linux, which lends a camera once: it ends in
`camera.ErrInUse`.

## Photos, and reading the pictures

`cam.Photo()` is the picture that the camera gives now, as an `*image.RGBA` of the
app's own, and `cam.JPEG(quality)` the bytes of a file. Neither waits, so a handler
may call them.

`OnFrame` gives a function the pictures, to find a code in them:

```go
cam := camera.UseCamera(camera.Facing(camera.Back), camera.Size(640, 480),
	camera.OnFrame(func(f *camera.Frame) {
		if code, ok := readQR(f.Gray()); ok {
			setCode.Set(code)
		}
	}))
```

It runs on a goroutine, for one picture at a time: those that come meanwhile are
dropped, and nothing queues. `f.Gray()` is the camera's own memory and valid only
during the call; `f.Image()` is a copy to keep.

## Errors

| `errors.Is(err, ...)` | |
|---|---|
| `camera.ErrPermission` | The user said no, or took it back, or the page's `Permissions-Policy` forbids it. Most browsers do not ask again: the user allows it in the settings of the site. On Linux, the user may not open `/dev/video*`, or said no to the portal of a Flatpak; on Windows and macOS, its privacy settings |
| `camera.ErrInsecure` | The page is not on https, nor on localhost |
| `camera.ErrNoCamera` | There is none, or it was unplugged |
| `camera.ErrInUse` | Another program has it, or another `UseCamera` of the app |
| `camera.ErrUnsupported` | No camera on this system, or in this browser |
| `camera.ErrNotOpen` | Only of `Photo` and `JPEG`: the camera is closed or still starting |

## Privacy

- Open it when the user presses something that says what it is for, not when the app
  starts. A user who is asked without a reason says no, and the browser remembers.
- Say what happens to the pictures. Tela keeps none and sends none: the last one is in
  memory for `Photo` until the camera closes, and its view is emptied then.
- `JPEG` writes no metadata: no place, no time, no model.
- The ID of a camera tells one visitor from another: keep it in the user's settings, and
  do not send it to a server.

## On Linux

It uses the cameras that the kernel has as `/dev/video*` (V4L2): those of USB, and of
most laptops. Whoever is at the computer may open them, and the system asks nothing, so
ask in the app. Through SSH, or in a session that the system does not know, the user has
to be in the group `video`. After those it lists the ones that only PipeWire has, from
libcamera, as in some laptops and tablets. Tela speaks to it directly: there is nothing
to install with the app.

- Of what the camera has, Tela takes the size and the rate nearest to yours, and then
  what costs least. Most USB cameras give 1280 by 720 at 30 a second only as MJPEG, which
  takes about 10 ms of another core for each picture; 640 by 480 comes uncompressed, for
  less than 1 ms.
- The ID is made of the model and the serial number of the camera, so it is the same
  after a restart and on another port. Of two equal ones without a serial number, one has
  its port in it.
- A camera of libcamera needs PipeWire, its session manager (WirePlumber) and its plugin
  for libcamera, which some systems have in a package of its own: `Err` says so. Those
  cameras tell their side, so `Facing` works with them. Their light may stay on for some
  seconds after the app closes one, until PipeWire turns it off.
- In a Flatpak the cameras come through the camera portal, which asks the user the first
  time and needs no permission in the manifest. Before that, `Devices` says only that
  there is one. After a no, `Err` is `camera.ErrPermission`, and the portal does not ask
  again until the user allows it in the settings of the system. An app that has
  `--device=all` opens the cameras of the kernel, without asking.
- A snap needs its `camera` interface connected.

## On Windows

It uses Media Foundation: the cameras of laptops, those of USB, and the virtual ones
that other programs make.

- Windows asks the user nothing, but its privacy settings may keep the cameras from the
  app. `Err` is then `camera.ErrPermission`, and says where they are: **Settings >
  Privacy & security > Camera**, with "Camera access" and "Let desktop apps access your
  camera". `tela.OpenURL("ms-settings:privacy-webcam")` opens them. A Windows 11 that
  Microsoft tests asks the user the first time: the camera waits for the answer.
- The size and the rate are chosen as on Linux. MJPEG is decoded by Windows, in about 5 ms
  of another core for 1280 by 720.
- The ID is the same after a restart, on the same port. On another port a camera without a
  serial number may have another.
- An N edition of Windows needs its Media Feature Pack, and a Windows Server the feature
  Server-Media-Foundation: without them `Err` is `camera.ErrUnsupported`.
- An [MSIX](CLI#msix) declares the camera with `tela.Services{Camera: "why"}`.

## On macOS

It uses AVFoundation: the Mac's camera, those of USB, an iPhone nearby (Continuity
Camera) and the virtual ones that other programs make. It is written from Apple's
documentation and was never run on a Mac.

- Say why in `tela.App`: `Services: tela.Services{Camera: "Scan tickets"}`. `tela build`
  and `tela package` write it as the `NSCameraUsageDescription`, with the entitlement.
  macOS shows it when it asks the user, at the first `Open`.
- macOS ends a program that asks without that text. Tela looks first: `Err` is then
  `camera.ErrPermission` and says what is missing.
- A program started from a terminal, as with `go run`, `tela run` or `tela dev`, asks in the name of
  the terminal, with its text and its permission. Terminal and iTerm2 have one. The
  terminal inside an editor may not: `Err` names the editor. Start it from Terminal.
- macOS asks once. After a no, the user allows it in **System Settings > Privacy &
  Security > Camera**. A profile or Screen Time may forbid it, and `Err` says so.
- The size and the rate are chosen as on Linux, and macOS decodes MJPEG.
- The first camera is the Mac's own. An iPhone, and the camera of a laptop whose lid is
  closed, come last.
- When the Mac sleeps, or macOS stops the camera, `Err` says so if no picture comes in
  three seconds. `cam.Open()` turns it on again.

## In a browser

The page needs https. `web.Handler` allows the camera to its own pages as it is; to
rule it out, `web.Header("Permissions-Policy", "camera=()")`. A page inside a frame of
another site needs `allow="camera"` in that frame.

All runs on the page's one thread, the app's frames and the copies of the pictures. On an
i5-10400 a picture of 1280 by 720 takes about 8 ms of it with WebGPU, and 26 ms with the
CPU renderer, which at 30 a second leaves little for the rest of the app: there, ask for
640 by 480 (12 ms) or for fewer a second. What `OnFrame` does comes on top.

Chromium, Firefox and Safari have what it uses. It is tested in Chromium only.

## Testing

```go
app := telatest.Mount(t, tela.C(Scanner))
app.Camera().Show(ticket) // an image.Image
app.Click(telatest.ByRole("button", "Take a photo"))

app.Camera().Refuse(camera.ErrPermission)
app.ExpectText("Try again")
```

`app.Camera()` also unplugs cameras (`Plug`) and says which are on (`On`), to check that
the light goes out; `telatest.WithCameras()` is a computer without one. No test turns on
the machine's camera.

Recording video to a file is not supported.
