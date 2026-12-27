// Copies a target to a drawable of a CAMetalLayer (metal_layer.go), whose
// pixels are BGRA: a render pass writes the channels in their order, which a
// copy between textures would not. Both have the same size.

#include <metal_stdlib>

using namespace metal;

struct Out
{
    float4 position [[position]];
};

// The triangle that covers the clip space.
vertex Out blitVertex(uint i [[vertex_id]])
{
    Out out;
    out.position = float4(float(i & 1u) * 4.0 - 1.0, float(i >> 1u) * 4.0 - 1.0, 0.0, 1.0);
    return out;
}

fragment float4 blitFragment(Out in [[stage_in]], texture2d<float> source [[texture(0)]])
{
    return float4(source.read(uint2(in.position.xy), 0).rgb, 1.0);
}
