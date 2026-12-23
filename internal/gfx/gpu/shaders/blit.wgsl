// Copies the pixels of a texture to a canvas (webgpu.js): Vulkan has no such
// shader, since it copies images of any two formats itself.
//
// The instance index holds the first pixel copied, x and y in 14 bits each,
// and in bit 28 whether every channel gets the alpha.

struct Out {
    @builtin(position) position: vec4f,
    @location(0) @interpolate(flat) first: u32,
}

@group(0) @binding(0) var source: texture_2d<f32>;

@vertex
fn vertex(@builtin(vertex_index) i: u32, @builtin(instance_index) first: u32) -> Out {
    return Out(vec4f(f32(i & 1u) * 4.0 - 1.0, f32(i >> 1u) * 4.0 - 1.0, 0.0, 1.0), first);
}

@fragment
fn fragment(@builtin(position) position: vec4f, @location(0) @interpolate(flat) first: u32) -> @location(0) vec4f {
    let c = textureLoad(source, vec2i(position.xy) + vec2i(i32(first & 16383u), i32((first >> 14u) & 16383u)), 0);
    return vec4f(select(c.rgb, c.aaa, (first >> 28u) != 0u), 1.0);
}
