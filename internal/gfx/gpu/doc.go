// Package gpu renders a gfx.DisplayList on the GPU, with the meaning the
// CPU rasterizer (internal/gfx/raster) gives it (ADR-282): the same
// options, premultiplied RGBA8 holding sRGB-encoded values, source-over on
// those values (ADR-007), into a target that keeps its pixels between
// frames, so a render of a region leaves the rest as it was. The
// rasterizer stays the reference: goldens are CPU-only, and this package's
// tests compare its output with the rasterizer's within a tolerance.
//
// # Two halves
//
// The Encoder turns a display list into a Frame: passes over targets, each
// of batches of instances, in a byte layout the shaders read, with the
// gradient ramps they look up, the kernels of their filters, the edges of
// the paths they cover and the pixels new in the textures they read. It knows no
// graphics API, has no build tag and is tested without a GPU. The geometry
// it computes on the CPU (snapping to the rasterizer's 1/256 pixel grid,
// inverse transforms, gradient coefficients) is in float64 and fusion-safe
// (ADR-041), then written as float32 relative to each instance's origin.
//
// A Device executes frames. The one of the desktop and of Android is Vulkan
// (vulkan.go, over internal/vk), compiled with the build tag telagpu on
// Linux, Windows and Android (ADR-281); a browser and an iPhone have others,
// described at the end. Without the tag, and on other systems, Open returns
// ErrUnavailable and nothing of Vulkan or purego is linked.
//
// # What is drawn
//
// Every command of a display list is drawn. Most of it by one pipeline,
// the quad (shaders/quad.vert, quad.frag): an instance is a device
// rectangle whose fragment shader evaluates, per pixel, a coverage, the
// clips, and a paint.
//
//   - FillRect, FillRRect and DrawShadow: the coverage of a rectangle or
//     rounded rectangle, and the closed-form shadow of one (ADR-017),
//     computed by the shader.
//   - FillPath and StrokePath: the coverage the shader computes from the
//     edges of the path once flattened, or of the boundary of what it
//     covers (edges.go, overlap.go; ADR-326, ADR-333); for a few kinds of
//     path, coverage rasterized on the CPU by the rasterizer's own code
//     (raster.Masker) and read from the coverage atlas (cover.go).
//   - DrawGlyphRun: the rasterizer's cached masks and sprites, under its
//     own keys, read from the atlases; the glyphs it does not cache are
//     paths, and display lists encoded in place (glyph.go).
//   - DrawImage: the image's texture, sampled as the rasterizer samples
//     its pixels (image.go).
//   - Paints: a solid color, any gradient or an image pattern, on all of the
//     above (paint.go).
//   - PushClipRect, PushClipRRect and PushClipPath, nested in any way: the
//     scissor, one shape in the instance, and one clip mask in the
//     coverage atlas that holds the product of the others (clip.go).
//   - PushTransform, Marker and Bracket.
//   - PushLayer and PopLayer: the layer is drawn into an offscreen target
//     and composited by an instance that paints its pixels, with its
//     opacity, its mask and its blend mode or Porter-Duff operator, through
//     the clip around it (layer.go): over the whole of that clip for an
//     operator that clears what the layer leaves transparent
//     (gfx.BlendMode.Unbounded). Its filters, and those of a BackdropFilter, are steps of
//     a second pipeline, the filter (shaders/filter.frag), between
//     offscreen targets (filter.go).
//
// The insides of shapes that the quad draws without coverage, clips or a
// paint of its own (FlagFull: a solid fill, a layer or a filtered backdrop
// composited source-over without a mask) are drawn by the plain pipeline
// (shaders/plain.frag) instead: the same arithmetic in a shader without
// the quad's shape, clip and paint code, which a device runs faster
// (measured on the UHD 630: solid insides 1.6 to 2.1 Gpx/s, backdrops
// painted from the cache 0.4 to 0.8), and without the device's blending
// (PipelineOpaque) where the source is opaque. Copies of pixels between
// targets of FormatRGBA8 go the same way, and the pixels an operator clears
// inside a clip that falls on their boundaries. TestPlain checks that they
// draw the quad's pixels, bit for bit. The insides of images and the soft
// shadows without clips are drawn by the quad's own shader, compiled again
// for them alone (PipelineImage, PipelineShadow).
//
// What a device cannot draw is never drawn wrong silently:
// Frame.Unsupported, and the Result of a Render, name it. That is only
// what is larger than the device's textures (the mip level a pattern
// samples, or a layer grown for its filters, beyond 16384 pixels on the
// devices of today). A larger image is drawn in tiles (image.go).
//
// # Targets and passes
//
// A frame is a list of passes, executed in order. A pass draws into the
// destination or into an offscreen target of a pool the Encoder keeps on
// the device (target.go), with the pixels of other targets as textures;
// a pass never reads the target it draws into. A pass that does not clear
// goes on over the pixels its target holds: the pass of a surface ends
// where a layer or a backdrop filter starts and goes on after it, and
// where an atlas is emptied in the middle of a frame.
//
// A layer is a pass into a target as large as the pixels it composites
// (grown by the reach of its filters, as the rasterizer's surface is),
// cleared first, encoded without the clip around the layer; its mask is
// its list drawn into another target; a blend mode other than source-over
// reads the pixels under the layer from a copy, since a fragment cannot
// read the target it writes, and its shader computes the W3C formula on
// 8-bit values, with the rasterizer's integers where it has them. An
// operator that clears the backdrop where its source is transparent is
// composited over the whole clip around the layer, which the bounds of its
// command are, and also when nothing of the layer shows (it is empty, or
// at opacity 0): the source is then not drawn and not read. At the root of
// a list the operators work on the pixels of the destination. A
// backdrop filter ends the pass of its surface, filters the surface's
// pixels into a target (mirrored at the shape's bounds, like the
// rasterizer's) and paints the result through the shape when the pass
// goes on.
//
// A blur is a kernel per axis whose weights are data: the rasterizer's
// own kernel for small deviations, and for larger ones blocks of pixels,
// blurred and interpolated back, as the rasterizer's large blurs are
// (filter.go says how the two differ, and by how much). Texels are read
// by their whole coordinates and never filtered by the device, so the
// pixels of a filter do not depend on the target it runs in.
//
// A region that backdrop filters read beyond is grown as the rasterizer
// grows it (raster.BackdropRegion) and rendered into an offscreen target
// that starts from the destination's pixels there, or from the clear
// color, and only the region is copied to the destination: the pixels
// beyond the region are the previous frame's final ones, not the backdrop
// a filter in the middle of the list is to read.
//
// # Pixels of a target
//
// A target that holds a window's frames (core's GPU frame, ADR-281's
// readback) is also copied from and inside. Neither goes through the
// Encoder, and each call is one submission that is waited for:
//
//   - ReadPixels copies rectangles into an image: the damage of a frame in
//     one call. The pixels cross a buffer in cached host memory (the
//     write-combined memory some drivers list first is read at a fifteenth
//     of the speed) and are copied again into the image;
//   - Shift moves a rectangle inside the target, as a scroll does to the
//     pixels of a framebuffer, through a surface the device keeps for it
//     (a copy of an image onto itself may not overlap), which Trim gives
//     up.
//
// A device that reports that it is lost stays lost: every call returns
// ErrDeviceLost from then on, Close still destroys what it holds, and the
// caller draws with the CPU rasterizer. A wait for a submission that fails,
// a timeout included, counts as lost too: the submission may still run,
// so nothing it uses may be reused or destroyed until Close waits for it.
//
// # Presenting without a copy
//
// A window that shows dmabufs (ADR-281, ADR-283) is given images the
// device exports (export.go): the Vulkan device on Linux is an Exporter
// when the driver has the extensions (external memory as dmabufs, DRM
// format modifiers). NewExport makes an image in the format ChooseExport
// picks among the pairs of DRM format and modifier a window accepts and
// the pairs the device exports, with the modifier the driver prefers, and
// Export.CopyFrom copies rectangles of a target into it in one
// submission that is waited for: the image is handed over finished, since
// no fence travels with it. An exported image is only ever copied into,
// never drawn into, so the modifiers a device cannot render with still
// serve (NVIDIA's linear one); a format in the other byte order (XRGB8888,
// all an X server takes) is written by a blit, which converts and, between
// two 8-bit formats at the same size, changes no value (TestExport).
// The target stays the frame: the buffers of a window are copies that lag
// it, each by its own number of frames, and what each lacks is their
// owner's to track (core's GPUSwapchain).
//
// # Presenting through a swapchain on a window
//
// On Windows the Vulkan device is a WindowPresenter (swapchain.go,
// ADR-289): NewSwapchain makes a VkSurfaceKHR of a window's HWND
// (VK_KHR_win32_surface, which Open enables on the instance there) and
// returns a Swapchain, which makes a FIFO swapchain of the surface's extent
// with its minimum image count and one more, 8-bit BGRA (or RGBA) in the
// sRGB color space and no sRGB format, opaque alpha. A present acquires
// an image without waiting, copies into it the rectangles of the target
// it lacks (each image keeps its own account; a new image lacks
// everything) and presents it with the rectangles the window lacks
// (VK_KHR_incremental_present where the driver has it). A swapchain out of
// date or suboptimal is made again, a minimized window (an extent of 0x0)
// gets no present, and a frame that finds no image free or the window at
// another size is presented at the next one. The state machine is written
// against SwapchainOps and tested with a fake; the Vulkan side
// (vulkan_swapchain_surface.go) runs only on Windows and Android.
//
// On Android (ADR-394) the surface is of the Activity's ANativeWindow and
// the swapchain has the frame's size and no transform, whatever the surface
// says (vulkan_swapchain_android.go).
//
// # Drawing an application's GPU memory
//
// The content of an image may be a dmabuf an application drew into with
// its own graphics API (import.go, ADR-315, ADR-316): the Vulkan device on
// Linux is an Importer, DeviceID and ImportFormats are what an application
// is told to render on and in, Import makes an Imported of a buffer, once,
// and an image of it (gfx.NewExternalImage) is drawn from the memory, with
// no pixels read and nothing uploaded. Each Draw takes the buffer from the
// foreign queue family and gives it back, and returns when the GPU has
// finished with it. A descriptor is checked against the dmabuf, and the
// image the driver makes of it against the descriptor, before anything is
// submitted: what is wrong is an error of Import and never a lost device.
// Linear rows that the device samples badly or not at all are copied on
// the GPU into an image texture, once per frame. Whoever cannot draw from
// the memory (another device, the rasterizer) reads it back
// (Imported.Pixels).
//
// Open chooses the device: the one Config.Device or TELA_GPU_DEVICE
// names, else the one that has the DRM node of Config.DRM (the display
// server's, whose buffers need no copy), else the first discrete one, else
// the first integrated one; and with Config.HardwareOnly it refuses,
// before creating anything, a software renderer (ErrSoftwareDevice;
// ADR-288: every hardware device, integrated ones included, draws the
// frames faster than the CPU rasterizer since ADR-287).
//
// # Resources
//
// Frames draw with textures that outlive them. The Encoder decides what
// they hold; the device only stores pixels.
//
// The offscreen targets are a pool (target.go): textures in a few sizes,
// that a layer drawn frame after frame finds again, listed by every frame
// (Frame.Targets) and bounded like the rest. Their pixels live for a
// frame, but for the targets a BackdropCache keeps (below).
//
// The coverage atlas is an array texture of 8-bit pages (atlas.go) packed
// in shelves. It holds glyph masks, the coverage of the paths and strokes
// the shader does not compute from their edges, and clip masks, each found
// again by what makes its pixels (the rasterizer's glyph key; a path's
// content, its transform up to whole pixels, its rule or stroke style; the
// chain of a mask's clips). A picture larger than half a page is cut into
// tiles, and a tile that is empty or entirely covered is only noted. A large
// path is cut into pieces instead
// (pieces.go): the rectangles no edge comes near are drawn as plain fills
// or not at all, and a piece crossed only by vertical edges is one row
// rasterized and repeated. The mask of a rounded clip is cut into small
// tiles, and what is drawn where a clip or a mask covers entirely reads
// neither. The color atlas is the same for the RGBA sprites
// of color glyphs. An image has a texture of its own, named by its ID. So
// has each mip level a pattern samples, which the Encoder chooses as the
// rasterizer does and keeps for as long as a list shows a pattern of the
// image.
//
// A frame uploads only what is new: Frame.Data and Pass.Uploads for the
// atlases, Frame.Images for the images. A frame that draws what earlier
// frames drew uploads nothing. An image of a stream (gfx.NewStreamImage),
// as the frames of a video are, gives up the textures of those before it,
// and the device gives what a frame gives up to its new images of the same
// size: a stream lives in one texture, and no texture is made per frame
// (TestStreamTextures). Since a device mirrors what one Encoder
// decided, frames must be drawn in the order they were encoded:
// Frame.Res numbers the changes, a device refuses a frame it cannot follow
// (ErrResourcesLost), and the Renderer then starts over with a frame that
// uploads all it needs. One Renderer serves every target of a device.
//
// Memory is bounded (Limits) and follows use, like the rasterizer's
// scratch (raster/trim.go). When an atlas is full, the pictures the frame
// being encoded does not use are evicted, the oldest first. When the
// frame alone fills it, the frame is flushed: the pass ends with the
// instances encoded so far, which read the atlas as it is, and a new pass
// goes on in the emptied atlas with uploads of its own, so the pixels are
// right whatever the limits. EndFrame, called once per frame, gives up the
// pictures, images, offscreen targets and cached shapes that no frame
// used for idleFrames frames, and the pages left empty. Rest, for windows
// that rest, gives up what only saves an allocation (the pool's targets,
// the scratch, the device's staging and readback buffers, the images no
// window shows) and keeps what saves work (the atlases, the images on
// screen, the cached backdrops), so the frame after a rest uploads nothing
// it drew before; Trim gives up everything, on the device too. Without
// either an Encoder keeps what it has until its limits make it evict.
//
// # Work not done
//
// A BackdropCache (backdropcache.go, Options.Backdrops) keeps the output
// of each backdrop filter of a target's frames in a target of its own, as
// raster.BackdropCache does for the rasterizer (ADR-200): its owner says
// which filters kept their input from one frame to the next, and which
// changed it only inside the frame's damage (those are written over by
// the frame's renders). A filter drawn from its entry reads nothing, so
// the region does not grow for it. The frames that draw from an entry
// need the device that drew it: a frame that makes one counts as a change
// of the resources.
//
// What an opaque command hides is not drawn (cull.go): an opaque fill (an
// opaque image repeated along both axes too) or image, or a backdrop drawn
// from an opaque entry, hides what the list paints before it inside the
// pixels it covers entirely, unless something in between reads them: a
// backdrop filter, a layer with a blend mode, over all its clip for an
// unbounded operator. An entry is not opaque when an operator before its
// filter can have cleared what that reads. A command it hides whole is
// skipped, a large one it hides in part is cut around it. Most of a glass
// pane's backdrop comes from the cache, so a render inside it starts at the
// pane.
//
// The inside of a large shape (a fill, an image, a layer's or a backdrop's
// composite) is drawn apart from its edges with FlagFull: the shader
// computes neither its coverage nor the clips there, and an outer shadow
// skips the inside of its box, where it paints nothing. A layer that only
// fades one rectangle on pixel boundaries (a scrim) is that rectangle with
// the opacity on its coverage (FlagOpacity), without a target. An operator
// that clears a clip on pixel boundaries is one instance, without a copy of
// what is under it. None of
// this depends on the region rendered, nor changes a pixel.
//
// # How it follows the rasterizer
//
// A pixel's value is a function of its coordinates and of its instance
// only, and an instance does not depend on the region rendered (nor do the
// pictures it reads: a path's coverage and a clip's mask are rasterized by
// whole tiles, never cut to the region; a layer's target is as large as
// the region needs, but its pixels are functions of their device
// coordinates), so a render of a region gives the pixels of a full
// render, bit for bit (TestRegion), through layers, filters and backdrop
// filters too.
//
// Coverage is the area of the pixel inside the shape, rounded to 8 bits
// like the rasterizer's, and multiplied like it by the clip's. Under
// transforms that keep rectangles axis-aligned (flips and quarter turns
// included) the shape is in device space on the rasterizer's 1/256 pixel
// grid: a rectangle's area is the product of two overlaps, exactly the
// rasterizer's value, and a corner's ellipse takes away the area outside
// it, integrated by Gauss-Legendre quadrature of a form without
// cancellation (the rasterizer has it in closed form, in float64). Under
// rotations and skews, where the rasterizer fills a path, a rectangle is
// a parallelogram whose area inside the pixel is exact (the sum the
// rasterizer accumulates per edge), and a corner's ellipse is its tangent
// near the pixel bent by its curvature. The rasterizer flattens those
// corners to polygons within raster.FlattenTolerance (0.1 pixel), so the
// pixels along them differ by up to that much coverage; elsewhere the two
// agree within a level or two.
//
// A solid paint is the rasterizer's premultiplied 8-bit color. A gradient
// computes its parameter at the pixel center with the rasterizer's
// geometry, in float32, and looks its color up in the ramps the
// rasterizer bakes (raster.GradientRamp), entry by entry, so stops,
// Oklab interpolation and hard stops are its own. A pixel whose center is
// exactly on a discontinuity (a hard stop, a conic seam, a cone's edge)
// can take the other side.
//
// A shadow is raster/shadow.go's formula: the blurred rectangle as a
// product of two box-filtered erf integrals, minus the blurred region
// between each corner's box and its ellipse, split where the arc's slope
// is 1 and integrated by Gauss-Legendre panels along. The rasterizer
// tabulates this per row and column; the shader evaluates it per pixel,
// over the part of each piece within the Gaussian's reach. Under a scale
// and a translation the Gaussian is evaluated in device space, under any
// other transform in the command's local space; the rasterizer does the
// latter only for rotations with a uniform scale, and blurs a mask
// otherwise, so shadows under skews differ (see shadow.go).
//
// The coverage of paths, strokes, glyphs and clip masks is the
// rasterizer's, bit for bit: the same flattening at raster.FlattenTolerance,
// the same grid, the same rules, the same stroke outlines, the same glyph
// cache. A path is rasterized without the whole pixels of its translation
// and placed at them, which moves a picture and not its values. A path the
// shader covers from its edges has the same polygon, flattened and
// snapped like the rasterizer's, and the exact area of each pixel inside
// it, in float32 where the rasterizer truncates to its grid: within two
// levels of the rasterizer's (TestEdgeCoverage). Nested masks multiply
// with the rasterizer's rounding; a clip carried by the instance
// multiplies in another order, a level at most.
//
// An image is sampled with the rasterizer's arithmetic: the pixel that
// contains the point, or four pixels with weights quantized to 1/256 and
// summed in integers, clamped to the source rectangle. The point is
// computed in float32: the weights can differ by 1/256, and a pixel center
// exactly on the boundary of two pixels of an image sampled by its nearest
// pixel can take the other one. A pattern's point is computed in two parts
// (splitCoord), so that its pixels and weights are the rasterizer's but
// within a ten millionth of a boundary: pixel art meets boundaries often.
//
// A layer is composited on 8-bit values: its opacity times its mask's
// coverage times the clip's, each product rounded like the rasterizer's,
// and for the blend modes and the operators the rasterizer's exact integer
// formulas (its
// float64 ones in float32 for color-dodge, color-burn, soft-light and the
// non-separable modes, a level of difference in places). A color matrix
// is the rasterizer's arithmetic in float32; a drop shadow's composite
// its integers. Blurs are within a level or two of the rasterizer's (see
// filter.go), which a color matrix after them scales.
//
// Blending is the device's: source-over on the encoded values, which the
// API only requires at the precision of the target. Measured (TestBlend):
// Mesa on Intel blends at high precision, within a level of the
// rasterizer's exact rounding on a few pixels; NVIDIA rounds the source
// to 8 bits first, a level of difference on about half the pixels of a
// translucent fill.
//
// # Tests
//
// The encoder's tests run everywhere. The tests of the device need the
// tag and skip without Vulkan; they run on every physical device.
// TestCompare renders the rasterizer's shared golden scenes
// (internal/gfx/gfxtest) and this package's at scales 1, 1.5 and 2 and
// compares the pixels with the rasterizer's under the tolerance of
// ADR-282, which lives in compare_test.go with the scenes that need
// another one and why. With TELA_GPU_DUMP=dir it writes the two images
// and their difference; with TELA_VK_VALIDATE=1 the tests run under the
// Khronos validation layer and fail on anything it reports, a texture left
// alive included. The logic of the resources (packing, eviction, keys,
// flushes, clip stacks) is tested without a device, by applying the
// uploads of frames to atlases in memory and checking what every instance
// reads (resources_test.go); so are the passes of layers and filters,
// their targets and what they read (layer_test.go), the operators and the
// patterns (canvas_test.go), the images of imported
// memory and of streams (import_test.go), and the kernels of the
// blurs against the rasterizer's (TestBlurKernels). TestCanvasRandom
// compares random lists of layers, operators and patterns. The tests of the
// imports (vulkan_import_test.go) play the application with a second device,
// of the same GPU and of the other one.
//
// # Shaders
//
// The shaders are GLSL sources (quad.vert, quad.frag, plain.frag,
// filter.frag) compiled to SPIR-V by go generate
// (glslangValidator, a development tool); the .spv files are checked in
// and embedded. The set is fixed: nothing is generated at run time.
//
// # In a browser
//
// The device of a program for GOOS=js is WebGPU's (webgpu_js.go, ADR-354).
// It needs no build tag, and draws the same frames with the same shaders,
// ported to WGSL function by function (shaders/*.wgsl, embedded as they
// are). TestLiveDevice runs the comparisons with the rasterizer in a
// Chromium, on each GPU of the machine.
//
// # On a phone
//
// The device of a program for iOS is Metal's (metal_ios.go, over
// internal/metal, ADR-395), with the build tag telagpu. Its shaders are the
// SPIR-V ones translated (shaders/metal.sh writes shaders/*.metal, which are
// checked in, embedded, and compiled by the system when the device opens);
// TestMetalShaders fails when they are not those of the SPIR-V. Like the
// browser's, it does not wait for the GPU: the frames of up to three
// submissions are on their way, and an error comes after the frame it
// spoiled. A Layer presents targets on a window's CAMetalLayer
// (metal_layer_ios.go). The tests of the device run in an app on the phone.
package gpu

//go:generate glslangValidator --quiet -V -o shaders/quad.vert.spv shaders/quad.vert
//go:generate glslangValidator --quiet -V -o shaders/quad.frag.spv shaders/quad.frag
//go:generate glslangValidator --quiet -V -o shaders/filter.frag.spv shaders/filter.frag
//go:generate glslangValidator --quiet -V -o shaders/plain.frag.spv shaders/plain.frag
//go:generate sh shaders/metal.sh
