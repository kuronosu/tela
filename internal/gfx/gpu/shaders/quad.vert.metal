// Made from quad.vert.spv by metal.sh: do not edit.
// sha256 382b39dcbdddd7c41d689e937d9fc60723ac1ee4560eb377fb4bd689839a7a88

#include <metal_stdlib>
#include <simd/simd.h>

using namespace metal;

struct Instance
{
    float4 bounds;
    uint4 head;
    float4 paint[4];
    float4 corners[2];
    float4 rest[16];
};

struct Instances
{
    Instance items[1];
};

struct Target
{
    float2 scale;
    float2 origin;
};

struct main0_out
{
    int outIndex [[user(locn0)]];
    float4 gl_Position [[position]];
};

vertex main0_out main0(const device Instances& instances [[buffer(0)]], constant Target& target [[buffer(7)]], uint gl_InstanceIndex [[instance_id]], uint gl_VertexIndex [[vertex_id]])
{
    main0_out out = {};
    float2 pixel;
    if ((((device uint*)&instances.items[int(gl_InstanceIndex)].head)[0u] & 7u) == 7u)
    {
        float4 c = instances.items[int(gl_InstanceIndex)].corners[int(gl_VertexIndex) >> 1];
        float2 _53;
        if ((int(gl_VertexIndex) & 1) == 0)
        {
            _53 = c.xy;
        }
        else
        {
            _53 = c.zw;
        }
        pixel = _53;
    }
    else
    {
        float4 b = instances.items[int(gl_InstanceIndex)].bounds;
        float2 corner = float2(float(int(gl_VertexIndex) & 1), float(int(gl_VertexIndex) >> 1));
        pixel = mix(b.xy, b.zw, corner);
    }
    out.gl_Position = float4(((pixel - target.origin) * target.scale) - float2(1.0), 0.0, 1.0);
    out.outIndex = int(gl_InstanceIndex);
    out.gl_Position.y = -(out.gl_Position.y);    // Invert Y-axis for Metal
    return out;
}

