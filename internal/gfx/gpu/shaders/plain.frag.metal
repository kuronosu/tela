// Made from plain.frag.spv by metal.sh: do not edit.
// sha256 572a7cb1c9444a350a189732f81d979ff04580aa78e24fedb2decf3812afd51a

#pragma clang diagnostic ignored "-Wmissing-prototypes"

#include <metal_stdlib>
#include <simd/simd.h>

using namespace metal;

struct Instance
{
    float4 bounds;
    uint4 head;
    float4 rest[21];
    int4 tex;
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
    float4 outColor [[color(0)]];
};

struct main0_in
{
    int inIndex [[user(locn0)]];
};

static inline __attribute__((always_inline))
int imul8(thread const int& a, thread const int& b)
{
    int t = (a * b) + 128;
    return (t + (t >> 8)) >> 8;
}

fragment main0_out main0(main0_in in [[stage_in]], const device Instances& instances [[buffer(0)]], constant Target& target [[buffer(7)]], texture2d<float> image [[texture(0)]], float4 gl_FragCoord [[position]])
{
    main0_out out = {};
    uint flags = ((device uint*)&instances.items[in.inIndex].head)[0u];
    if ((flags & 8192u) == 0u)
    {
        float cov = 255.0;
        if ((flags & 32768u) != 0u)
        {
            cov = float(((device uint*)&instances.items[in.inIndex].head)[1u] & 255u);
        }
        out.outColor = unpack_unorm4x8_to_float(((device uint*)&instances.items[in.inIndex].head)[2u]) * (cov / 255.0);
        return out;
    }
    float2 center = gl_FragCoord.xy + target.origin;
    int2 px = int2(floor(center));
    uint lp = ((device uint*)&instances.items[in.inIndex].head)[1u];
    int k = int(lp & 255u);
    int4 s = int4((image.read(uint2((px + instances.items[in.inIndex].tex.xy)), 0) * 255.0) + float4(0.5));
    int c = 255;
    if ((lp & 16777216u) != 0u)
    {
        int param = s.x;
        int param_1 = k;
        int param_2 = s.y;
        int param_3 = k;
        int param_4 = s.z;
        int param_5 = k;
        int param_6 = s.w;
        int param_7 = k;
        s = int4(imul8(param, param_1), imul8(param_2, param_3), imul8(param_4, param_5), imul8(param_6, param_7));
    }
    else
    {
        int param_8 = k;
        int param_9 = c;
        c = imul8(param_8, param_9);
    }
    bool _177 = (lp & 33554432u) == 0u;
    bool _189;
    if (_177)
    {
        bool _181 = c == 0;
        bool _188;
        if (!_181)
        {
            _188 = s.w == 0;
        }
        else
        {
            _188 = _181;
        }
        _189 = _188;
    }
    else
    {
        _189 = _177;
    }
    if (_189)
    {
        discard_fragment();
        return out;
    }
    out.outColor = float4(s) * (float(c) / 65025.0);
    return out;
}

