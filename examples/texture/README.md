# texture

Content the application renders itself, inside a Tela window (`tela.UseTexture`
and `h.Texture`): one of three animated scenes (a ringed planet, misty mountains,
folds of satin) drawn by the example's own Vulkan code on the GPU that draws
Tela's windows. Tela composes it as any image, clipped by a rounded card, under a
label and beside the controls.

![texture](../../docs/images/texture.png)

## Run it

It is a module of its own (`go.mod` here), because it uses a graphics API: Vulkan,
called without cgo, which links a Linux binary to the C library. Run everything
from this folder (`cd examples/texture`).

```sh
CGO_ENABLED=0 go run -tags telagpu .   # no copy of a frame leaves the GPU (Linux)
CGO_ENABLED=0 go run .                 # the same scenes drawn in Go (also TELA_RENDERER=cpu)
CGO_ENABLED=0 go run github.com/kuronosu/tela/cmd/tela snapshot --preview Planet --size 1180x660 --scale 2 -o texture.png .
```

The other previews are `Mountains` and `Satin`. On Windows and macOS the scenes
are drawn in Go. It is also online at <https://telaui.dev/examples/texture/>,
drawn on the page's one thread at a lower resolution.

## How it is laid out

| Files | What is in them |
|---|---|
| `main.go`, `view.go` | The window and its controls |
| `frames.go`, `stream.go` | What uses Tela's textures: the hook that fills the window's texture, and the loop that draws |
| `painter.go`, `software.go`, `gpu_linux.go`, `status.go` | Who draws a frame and submits it, and what the window says of it |
| `scene.go`, `shade.go`, `planet.go`, `mountains.go`, `satin.go`, `shaders/` | The scenes, which know nothing of Tela |
| `vulkan/` | The example's own Vulkan renderer |

## What it teaches

| Topic | What to look at | Where |
|---|---|---|
| A loop that follows the window | A `tela.UseGo` goroutine waits for `Texture.NextFrame`, draws at a share of `Texture.Size` and submits. There is no timer: paused or out of sight, nothing runs. `Texture.OnResize` wakes a paused loop | `stream.go`, `frames.go` |
| Frames without a copy | `Texture.Device` names Tela's GPU and its formats; each buffer is imported once (`Texture.Import`) and submitted with a `tela.SyncFile`, and `Release` gives it back | `gpu_linux.go`, `vulkan/` |
| Frames as pixels | `Texture.SubmitImage`, which works everywhere and is the fallback when Vulkan fails (the window says why) | `software.go`, `painter.go` |
| Another GPU | Linear buffers in system memory for a GPU that is not Tela's | `gpu_linux.go` |
| Reduced motion | `tela.UseReducedMotion`: a still until Play | `view.go` |
| Ending a loop | On unmount the loop ends and waits until Tela lets go of every buffer before it closes the device | `stream.go`, `gpu_linux.go` |

The shader and the Go code draw the same pixels within one level (`scene.go`,
`shaders/`). After changing a shader run `go generate` (glslangValidator): the
`.spv` files are checked in.

## Test it

```sh
CGO_ENABLED=0 go test ./...                # goldens and aria need no GPU
CGO_ENABLED=0 go test -tags telagpu ./...  # also the frames imported by Tela's renderer
CGO_ENABLED=0 go test -run xxx -bench .    # time per frame of both renderers
```

The Vulkan tests run on every GPU of the system, skip without one, and compare
with the software renderer. `TELA_VK_VALIDATE=1` turns on the validation layer.
