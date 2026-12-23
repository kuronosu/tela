// The WGSL of quad.vert, for WebGPU (webgpu_js.go). The two are kept equal
// statement by statement: a change in one is made in the other, and
// TestCompare runs on both. Read the comments there; the ones here only say
// what WGSL needs otherwise.
//
// Clip space has y up in WebGPU and down in Vulkan.

struct Instance {
    bounds: vec4f,
    head: vec4u,
    paint: array<vec4f, 4>,
    corners: array<vec4f, 2>,
    rest: array<vec4f, 16>,
}

const EDGES = 7u;

// quad.vert's push constants.
struct Target {
    scale: vec2f,
    origin: vec2f,
}

struct Out {
    @builtin(position) position: vec4f,
    @location(0) @interpolate(flat) index: u32,
}

@group(0) @binding(0) var<storage, read> instances: array<Instance>;
@group(0) @binding(7) var<uniform> tgt: Target;

@vertex
fn main(@builtin(vertex_index) vertex: u32, @builtin(instance_index) index: u32) -> Out {
    var pixel: vec2f;
    if ((instances[index].head.x & EDGES) == EDGES) {
        let c = instances[index].corners[vertex >> 1u];
        pixel = select(c.zw, c.xy, (vertex & 1u) == 0u);
    } else {
        let b = instances[index].bounds;
        let corner = vec2f(f32(vertex & 1u), f32(vertex >> 1u));
        pixel = mix(b.xy, b.zw, corner);
    }
    let p = (pixel - tgt.origin) * tgt.scale - 1.0;
    return Out(vec4f(p.x, -p.y, 0.0, 1.0), index);
}
