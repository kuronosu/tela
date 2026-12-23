#version 450

// Its twin for WebGPU is quad.vert.wgsl: a change here is made there too
// (TestShaderTwins).
//
// Vertex shader of the quad and filter pipelines (ADR-282): one instance
// is one rectangle of pixels of the target, drawn as a triangle strip of
// four vertices without vertex buffers; or, for an instance whose coverage
// is computed from edges (ADR-326), the parallelogram its shape slot holds,
// which the fragment shader cuts to the rectangle. Everything else about
// the instance is read by the fragment shader, by its index.
//
// Compiled to quad.vert.spv by `go generate ./internal/gfx/gpu`.

// The layout of an instance is defined in frame.go (InstanceSize bytes:
// 24 slots of 16 bytes); only the first slots matter here.
struct Instance {
    vec4 bounds;     // x0, y0, x1, y1 in the space of the pass (whole numbers)
    uvec4 head;      // the flags first; a filter instance's step
    vec4 paint[4];
    vec4 corners[2]; // FlagCoverEdges: the corners, in the order of the strip
    vec4 rest[16];
};

// The flags of coverage from edges (FlagCoverEdges): the atlas kind and a
// local shape. A filter instance's step is below 3.
const uint EDGES = 7u;

layout(std430, set = 0, binding = 0) readonly buffer Instances {
    Instance items[];
} instances;

layout(push_constant) uniform Target {
    vec2 scale;  // pixels of the target to clip space: 2 / size
    vec2 origin; // the coordinates of the target's first pixel in the space of the pass
} target;

layout(location = 0) flat out int outIndex;

void main() {
    vec2 pixel;
    if ((instances.items[gl_InstanceIndex].head.x & EDGES) == EDGES) {
        vec4 c = instances.items[gl_InstanceIndex].corners[gl_VertexIndex >> 1];
        pixel = (gl_VertexIndex & 1) == 0 ? c.xy : c.zw;
    } else {
        vec4 b = instances.items[gl_InstanceIndex].bounds;
        vec2 corner = vec2(float(gl_VertexIndex & 1), float(gl_VertexIndex >> 1));
        pixel = mix(b.xy, b.zw, corner);
    }
    gl_Position = vec4((pixel - target.origin) * target.scale - 1.0, 0.0, 1.0);
    outIndex = gl_InstanceIndex;
}
