// The WGSL of plain.frag, for WebGPU (webgpu_js.go). The two are kept equal
// function by function: a change in one is made in the other, and TestPlain
// and TestCompare run on both. Read the comments there; the ones here only
// say what WGSL needs otherwise.

struct Instance {
    bounds: vec4f,
    head: vec4u,
    rest: array<vec4f, 21>,
    tex: vec4i,
}

struct Target {
    scale: vec2f,
    origin: vec2f,
}

@group(0) @binding(0) var<storage, read> instances: array<Instance>;
@group(0) @binding(7) var<uniform> tgt: Target;
@group(1) @binding(0) var image: texture_2d<f32>;

const LAYER = 8192u;
const OPACITY = 32768u;

const FADE = 1u << 24u;
const COPY = 1u << 25u;

fn imul8(a: i32, b: i32) -> i32 {
    let t = a * b + 128;
    return (t + (t >> 8u)) >> 8u;
}

@fragment
fn main(@builtin(position) position: vec4f, @location(0) @interpolate(flat) it: u32) -> @location(0) vec4f {
    let flags = instances[it].head.x;
    if ((flags & LAYER) == 0u) {
        var cov = 255.0;
        if ((flags & OPACITY) != 0u) {
            cov = f32(instances[it].head.y & 255u);
        }
        return unpack4x8unorm(instances[it].head.z) * (cov / 255.0);
    }
    let center = position.xy + tgt.origin;
    let px = vec2i(floor(center));
    let lp = instances[it].head.y;
    let k = i32(lp & 255u);
    var s = vec4i(textureLoad(image, px + instances[it].tex.xy, 0) * 255.0 + 0.5);
    var c = 255;
    if ((lp & FADE) != 0u) {
        s = vec4i(imul8(s.r, k), imul8(s.g, k), imul8(s.b, k), imul8(s.a, k));
    } else {
        c = imul8(k, c);
    }
    if ((lp & COPY) == 0u && (c == 0 || s.a == 0)) {
        discard;
        return vec4f();
    }
    return vec4f(s) * (f32(c) / 65025.0);
}
