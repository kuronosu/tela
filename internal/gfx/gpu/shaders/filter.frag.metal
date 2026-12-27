// Made from filter.frag.spv by metal.sh: do not edit.
// sha256 b187d624d25a3025b00ebc12f90aa614f0f359b49c926bf589be244dd0d2d88c

#pragma clang diagnostic ignored "-Wmissing-prototypes"

#include <metal_stdlib>
#include <simd/simd.h>

using namespace metal;

// Implementation of signed integer mod accurate to SPIR-V specification
template<typename Tx, typename Ty>
inline Tx spvSMod(Tx x, Ty y)
{
    Tx remainder = x - y * (x / y);
    return select(Tx(remainder + y), remainder, remainder == 0 || (x >= 0) == (y >= 0));
}

struct Taps
{
    float2 items[1];
};

struct Instance
{
    float4 bounds;
    uint4 head;
    int4 src;
    int4 srcRect;
    int4 axis;
    int4 aux;
    int4 auxRect;
    uint4 color;
    int4 mirror;
    uint4 post;
    float4 unused[14];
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
int mirror(thread int& i, thread const int& n)
{
    int period = 2 * n;
    i = spvSMod(i + (period * ((4194304 / period) + 1)), period);
    int _78;
    if (i < n)
    {
        _78 = i;
    }
    else
    {
        _78 = (period - 1) - i;
    }
    return _78;
}

static inline __attribute__((always_inline))
int2 mirrored(thread const int2& q, thread const int4& m)
{
    int2 d = q - m.xy;
    bool _99 = d.x < 0;
    bool _109;
    if (!_99)
    {
        _109 = d.x >= m.z;
    }
    else
    {
        _109 = _99;
    }
    if (_109)
    {
        int param = d.x;
        int param_1 = m.z;
        int _118 = mirror(param, param_1);
        d.x = _118;
    }
    bool _123 = d.y < 0;
    bool _133;
    if (!_123)
    {
        _133 = d.y >= m.w;
    }
    else
    {
        _133 = _123;
    }
    if (_133)
    {
        int param_2 = d.y;
        int param_3 = m.w;
        int _142 = mirror(param_2, param_3);
        d.y = _142;
    }
    return m.xy + d;
}

static inline __attribute__((always_inline))
float4 texel(thread int2& q, thread int4& srcRect, thread bool& srcMirrored, thread int4& srcMirror, texture2d<float> source, thread int2& srcOffset)
{
    bool _157 = q.x < srcRect.x;
    bool _166;
    if (!_157)
    {
        _166 = q.y < srcRect.y;
    }
    else
    {
        _166 = _157;
    }
    bool _175;
    if (!_166)
    {
        _175 = q.x >= srcRect.z;
    }
    else
    {
        _175 = _166;
    }
    bool _184;
    if (!_175)
    {
        _184 = q.y >= srcRect.w;
    }
    else
    {
        _184 = _175;
    }
    if (_184)
    {
        return float4(0.0);
    }
    if (srcMirrored)
    {
        int2 param = q;
        int4 param_1 = srcMirror;
        q = mirrored(param, param_1);
    }
    return source.read(uint2((q + srcOffset)), 0);
}

static inline __attribute__((always_inline))
int2 floorDiv(thread const int2& a, thread const int2& b)
{
    return ((a + int2(8388608)) / b) - (int2(8388608) / b);
}

static inline __attribute__((always_inline))
float unit8(thread const float& v)
{
    return floor((precise::clamp(v, 0.0, 1.0) * 255.0) + 0.5);
}

static inline __attribute__((always_inline))
uint4 colorMatrix(thread const uint4& s, thread const uint& at, const device Taps& taps)
{
    float4 c = float4(0.0);
    if (s.w > 0u)
    {
        c = float4(float3(s.xyz) / float3(float(s.w)), float(s.w) / 255.0);
    }
    float4 _297;
    float _321;
    float4 o;
    for (uint row = 0u; row < 4u; row++)
    {
        uint i = row * 5u;
        float2 a = taps.items[at + (i >> uint(1))];
        float2 b = taps.items[(at + (i >> uint(1))) + 1u];
        float2 d = taps.items[(at + (i >> uint(1))) + 2u];
        if ((i & 1u) == 0u)
        {
            _297 = float4(a, b);
        }
        else
        {
            _297 = float4(a.y, b, d.x);
        }
        float4 k = _297;
        if ((i & 1u) == 0u)
        {
            _321 = d.x;
        }
        else
        {
            _321 = d.y;
        }
        float last = _321;
        o[row] = precise::clamp(((((k.x * c.x) + (k.y * c.y)) + (k.z * c.z)) + (k.w * c.w)) + last, 0.0, 1.0);
    }
    float param = o.x * o.w;
    float param_1 = o.y * o.w;
    float param_2 = o.z * o.w;
    float param_3 = o.w;
    return uint4(uint(unit8(param)), uint(unit8(param_1)), uint(unit8(param_2)), uint(unit8(param_3)));
}

fragment main0_out main0(main0_in in [[stage_in]], const device Instances& instances [[buffer(0)]], constant Target& target [[buffer(7)]], const device Taps& taps [[buffer(5)]], texture2d<float> source [[texture(0)]], texture2d<float> content [[texture(1)]], float4 gl_FragCoord [[position]])
{
    main0_out out = {};
    uint step_ = ((device uint*)&instances.items[in.inIndex].head)[0u];
    uint flags = ((device uint*)&instances.items[in.inIndex].head)[1u];
    int2 p = int2(floor(gl_FragCoord.xy + target.origin));
    float4 v = float4(0.0);
    int4 srcRect = instances.items[in.inIndex].srcRect;
    int2 srcOffset = instances.items[in.inIndex].src.xy;
    int4 srcMirror = instances.items[in.inIndex].mirror;
    bool srcMirrored = (flags & 4u) != 0u;
    if (step_ == 0u)
    {
        int2 base = p * instances.items[in.inIndex].src.zw;
        uint first = ((device uint*)&instances.items[in.inIndex].head)[2u];
        uint n = ((device uint*)&instances.items[in.inIndex].head)[3u];
        int2 ax = instances.items[in.inIndex].axis.xy;
        int2 a = base + (ax * int2(int(((device float*)&taps.items[first])[0u])));
        int2 b = base + (ax * int2(int(((device float*)&taps.items[(first + n) - 1u])[0u])));
        int4 r = srcRect;
        if (srcMirrored)
        {
            r = int4(max(r.xy, srcMirror.xy), min(r.zw, (srcMirror.xy + srcMirror.zw)));
        }
        bool _515 = n > 0u;
        bool _523;
        if (_515)
        {
            _523 = a.x >= r.x;
        }
        else
        {
            _523 = _515;
        }
        bool _531;
        if (_523)
        {
            _531 = a.y >= r.y;
        }
        else
        {
            _531 = _523;
        }
        bool _539;
        if (_531)
        {
            _539 = b.x < r.z;
        }
        else
        {
            _539 = _531;
        }
        bool _547;
        if (_539)
        {
            _547 = b.y < r.w;
        }
        else
        {
            _547 = _539;
        }
        if (_547)
        {
            base += srcOffset;
            for (uint k = 0u; k < n; k++)
            {
                float2 tw = taps.items[first + k];
                v += (source.read(uint2((base + (ax * int2(int(tw.x))))), 0) * tw.y);
            }
        }
        else
        {
            for (uint k_1 = 0u; k_1 < n; k_1++)
            {
                float2 tw_1 = taps.items[first + k_1];
                int2 param = base + (ax * int2(int(tw_1.x)));
                float4 _613 = texel(param, srcRect, srcMirrored, srcMirror, source, srcOffset);
                v += (_613 * tw_1.y);
            }
        }
    }
    else
    {
        if (step_ == 1u)
        {
            int2 f = instances.items[in.inIndex].axis.xy;
            int2 t = ((int2(2) * (p - instances.items[in.inIndex].axis.zw)) + int2(1)) - f;
            int2 param_1 = t;
            int2 param_2 = int2(2) * f;
            int2 i = floorDiv(param_1, param_2);
            float2 w1 = float2(t - ((int2(2) * f) * i)) / float2(int2(2) * f);
            float2 w0 = float2(1.0) - w1;
            bool _672 = i.x >= srcRect.x;
            bool _680;
            if (_672)
            {
                _680 = i.y >= srcRect.y;
            }
            else
            {
                _680 = _672;
            }
            bool _689;
            if (_680)
            {
                _689 = (i.x + 1) < srcRect.z;
            }
            else
            {
                _689 = _680;
            }
            bool _698;
            if (_689)
            {
                _698 = (i.y + 1) < srcRect.w;
            }
            else
            {
                _698 = _689;
            }
            if (_698)
            {
                int2 q = i + srcOffset;
                v = (((source.read(uint2(q), 0) * w0.x) + (source.read(uint2((q + int2(1, 0))), 0) * w1.x)) * w0.y) + (((source.read(uint2((q + int2(0, 1))), 0) * w0.x) + (source.read(uint2((q + int2(1))), 0) * w1.x)) * w1.y);
            }
            else
            {
                int2 param_3 = i;
                float4 _755 = texel(param_3, srcRect, srcMirrored, srcMirror, source, srcOffset);
                int2 param_4 = i + int2(1, 0);
                float4 _762 = texel(param_4, srcRect, srcMirrored, srcMirror, source, srcOffset);
                int2 param_5 = i + int2(0, 1);
                float4 _773 = texel(param_5, srcRect, srcMirrored, srcMirror, source, srcOffset);
                int2 param_6 = i + int2(1);
                float4 _780 = texel(param_6, srcRect, srcMirrored, srcMirror, source, srcOffset);
                v = (((_755 * w0.x) + (_762 * w1.x)) * w0.y) + (((_773 * w0.x) + (_780 * w1.x)) * w1.y);
            }
        }
        else
        {
            int2 param_7 = p * instances.items[in.inIndex].src.zw;
            float4 _793 = texel(param_7, srcRect, srcMirrored, srcMirror, source, srcOffset);
            v = _793;
        }
    }
    if ((flags & 2u) != 0u)
    {
        int2 q_1 = p;
        uint4 c = uint4(0u);
        bool _810 = q_1.x >= ((device int*)&instances.items[in.inIndex].auxRect)[0u];
        bool _819;
        if (_810)
        {
            _819 = q_1.y >= ((device int*)&instances.items[in.inIndex].auxRect)[1u];
        }
        else
        {
            _819 = _810;
        }
        bool _828;
        if (_819)
        {
            _828 = q_1.x < ((device int*)&instances.items[in.inIndex].auxRect)[2u];
        }
        else
        {
            _828 = _819;
        }
        bool _837;
        if (_828)
        {
            _837 = q_1.y < ((device int*)&instances.items[in.inIndex].auxRect)[3u];
        }
        else
        {
            _837 = _828;
        }
        if (_837)
        {
            if ((flags & 8u) != 0u)
            {
                int2 param_8 = q_1;
                int4 param_9 = instances.items[in.inIndex].mirror;
                q_1 = mirrored(param_8, param_9);
            }
            c = uint4((content.read(uint2((q_1 + instances.items[in.inIndex].aux.xy)), 0) * 255.0) + float4(0.5));
        }
        float param_10 = v.w;
        uint k_2 = uint(unit8(param_10)) * (255u - c.w);
        v = float4((((c * uint4(65025u)) + (instances.items[in.inIndex].color * uint4(k_2))) + uint4(32512u)) / uint4(65025u)) / float4(255.0);
    }
    else
    {
        if ((flags & 1u) != 0u)
        {
            v = floor((precise::clamp(v, float4(0.0), float4(1.0)) * 255.0) + float4(0.5)) / float4(255.0);
        }
    }
    for (uint k_3 = 0u; k_3 < ((device uint*)&instances.items[in.inIndex].post)[1u]; k_3++)
    {
        uint4 param_11 = uint4((v * 255.0) + float4(0.5));
        uint param_12 = ((device uint*)&instances.items[in.inIndex].post)[0u] + (10u * k_3);
        v = float4(colorMatrix(param_11, param_12, taps)) / float4(255.0);
    }
    out.outColor = v;
    return out;
}

