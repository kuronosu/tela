// Made from quad.frag.spv by metal.sh: do not edit.
// sha256 fe7707a6bdbfee483b0dfae27b6c2200f22764267c361d1c590b399c8dbc7153

#pragma clang diagnostic ignored "-Wmissing-prototypes"
#pragma clang diagnostic ignored "-Wmissing-braces"

#include <metal_stdlib>
#include <simd/simd.h>

using namespace metal;

template<typename T, size_t Num>
struct spvUnsafeArray
{
    T elements[Num ? Num : 1];
    
    thread T& operator [] (size_t pos) thread
    {
        return elements[pos];
    }
    constexpr const thread T& operator [] (size_t pos) const thread
    {
        return elements[pos];
    }
    
    device T& operator [] (size_t pos) device
    {
        return elements[pos];
    }
    constexpr const device T& operator [] (size_t pos) const device
    {
        return elements[pos];
    }
    
    constexpr const constant T& operator [] (size_t pos) const constant
    {
        return elements[pos];
    }
    
    threadgroup T& operator [] (size_t pos) threadgroup
    {
        return elements[pos];
    }
    constexpr const threadgroup T& operator [] (size_t pos) const threadgroup
    {
        return elements[pos];
    }
};

template<typename T>
[[clang::optnone]] T spvFMul(T l, T r)
{
    return fma(l, r, T(0));
}

template<typename T, int Cols, int Rows>
[[clang::optnone]] vec<T, Cols> spvFMulVectorMatrix(vec<T, Rows> v, matrix<T, Cols, Rows> m)
{
    vec<T, Cols> res = vec<T, Cols>(0);
    for (uint i = Rows; i > 0; --i)
    {
        vec<T, Cols> tmp(0);
        for (uint j = 0; j < Cols; ++j)
        {
            tmp[j] = m[j][i - 1];
        }
        res = fma(tmp, vec<T, Cols>(v[i - 1]), res);
    }
    return res;
}

template<typename T, int Cols, int Rows>
[[clang::optnone]] vec<T, Rows> spvFMulMatrixVector(matrix<T, Cols, Rows> m, vec<T, Cols> v)
{
    vec<T, Rows> res = vec<T, Rows>(0);
    for (uint i = Cols; i > 0; --i)
    {
        res = fma(m[i - 1], vec<T, Rows>(v[i - 1]), res);
    }
    return res;
}

template<typename T, int LCols, int LRows, int RCols, int RRows>
[[clang::optnone]] matrix<T, RCols, LRows> spvFMulMatrixMatrix(matrix<T, LCols, LRows> l, matrix<T, RCols, RRows> r)
{
    static_assert(LCols == RRows, "column-row configuration mismatch");
    matrix<T, RCols, LRows> res;
    for (uint i = 0; i < RCols; i++)
    {
        vec<T, LRows> tmp(0);
        for (uint j = 0; j < LCols; j++)
        {
            tmp = fma(vec<T, LRows>(r[i][j]), l[j], tmp);
        }
        res[i] = tmp;
    }
    return res;
}

template<typename T>
[[clang::optnone]] T spvFAdd(T l, T r)
{
    return fma(T(1), l, r);
}

template<typename T>
[[clang::optnone]] T spvFSub(T l, T r)
{
    return fma(T(-1), r, l);
}

struct Shape
{
    float4 rect;
    float4 radX;
    float4 radY;
    float4 inv;
    float4 invT;
};

struct Edges
{
    float4 items[1];
};

struct Shape_1
{
    float4 rect;
    float4 radX;
    float4 radY;
    float4 inv;
    float4 invT;
};

struct Instance
{
    float4 bounds;
    uint4 head;
    float4 paint0;
    float4 paint1;
    float4 paint2;
    float4 paint3;
    Shape_1 shape;
    Shape_1 clip;
    Shape_1 blur;
    float4 sigma;
    float4 origin;
    int4 tex;
};

struct Instances
{
    Instance items[1];
};

struct RampSegments
{
    float4 items[1];
};

constant uint ONLY = 0u;
constant bool _3530 = (ONLY == 1u);
constant bool _3535 = (ONLY == 2u);
constant bool _3540 = (ONLY == 3u);

struct Target
{
    float2 scale;
    float2 origin;
};

constant spvUnsafeArray<float, 9> _352 = spvUnsafeArray<float, 9>({ -0.57735025882720947265625, 0.57735025882720947265625, -0.774596691131591796875, 0.0, 0.774596691131591796875, -0.86113631725311279296875, -0.3399810492992401123046875, 0.3399810492992401123046875, 0.86113631725311279296875 });
constant spvUnsafeArray<float, 9> _372 = spvUnsafeArray<float, 9>({ 1.0, 1.0, 0.5555555820465087890625, 0.888888895511627197265625, 0.5555555820465087890625, 0.3478548526763916015625, 0.6521451473236083984375, 0.6521451473236083984375, 0.3478548526763916015625 });

struct main0_out
{
    float4 outColor [[color(0)]];
};

struct main0_in
{
    int inIndex [[user(locn0)]];
};

static inline __attribute__((always_inline))
uint flagsOf(const device Instances& instances, thread int& inIndex)
{
    if (_3530)
    {
        return 16544u;
    }
    if (_3535)
    {
        return 65537u;
    }
    if (_3540)
    {
        return 65541u;
    }
    return ((device uint*)&instances.items[inIndex].head)[0u];
}

static inline __attribute__((always_inline))
float clampAvg(thread const float& a, thread const float& b)
{
    float lo = precise::min(a, b);
    float hi = precise::max(a, b);
    if (hi <= 0.0)
    {
        return 0.0;
    }
    if (lo >= 1.0)
    {
        return 1.0;
    }
    if ((hi - lo) < 9.9999997473787516355514526367188e-05)
    {
        return precise::clamp(0.5 * (lo + hi), 0.0, 1.0);
    }
    float _726;
    if (lo <= 0.0)
    {
        _726 = 0.0;
    }
    else
    {
        _726 = (0.5 * lo) * lo;
    }
    float gl = _726;
    float _738;
    if (hi >= 1.0)
    {
        _738 = hi - 0.5;
    }
    else
    {
        _738 = (0.5 * hi) * hi;
    }
    float gh = _738;
    return (gh - gl) / (hi - lo);
}

static inline __attribute__((always_inline))
float edgeArea(thread const float2& a, thread const float2& b)
{
    float ya = precise::clamp(a.y, 0.0, 1.0);
    float yb = precise::clamp(b.y, 0.0, 1.0);
    if (ya == yb)
    {
        return 0.0;
    }
    float slope = (b.x - a.x) / (b.y - a.y);
    float xa = a.x + ((ya - a.y) * slope);
    float xb = a.x + ((yb - a.y) * slope);
    float param = 1.0 - xa;
    float param_1 = 1.0 - xb;
    return (yb - ya) * clampAvg(param, param_1);
}

static inline __attribute__((always_inline))
float to8(thread const float& c)
{
    return floor((precise::clamp(c, 0.0, 1.0) * 255.0) + 0.5);
}

static inline __attribute__((always_inline))
float edgeCover(thread const int& first, thread const int& count, thread const float2& px, const device Edges& edges)
{
    float a = 0.0;
    for (int i = first; i < (first + count); i++)
    {
        float4 e = edges.items[i];
        float2 param = e.xy - px;
        float2 param_1 = e.zw - px;
        a += edgeArea(param, param_1);
    }
    float param_2 = precise::min(abs(a), 1.0);
    return to8(param_2);
}

static inline __attribute__((always_inline))
float halfPlane(thread const float& s, thread const float2& n)
{
    float2 a = abs(n);
    float hi = precise::max(a.x, a.y);
    float lo = precise::min(a.x, a.y);
    float h1 = 0.5 * (hi - lo);
    float h2 = 0.5 * (hi + lo);
    float t = abs(s);
    float c;
    if (t >= h2)
    {
        c = 0.0;
    }
    else
    {
        if (t <= h1)
        {
            c = 0.5 - (t / hi);
        }
        else
        {
            float e = h2 - t;
            c = (e * e) / ((2.0 * lo) * hi);
        }
    }
    float _682;
    if (s >= 0.0)
    {
        _682 = 1.0 - c;
    }
    else
    {
        _682 = c;
    }
    return _682;
}

static inline __attribute__((always_inline))
float arcCover(thread const float2& w, thread const float2& r, thread const float2& gx, thread const float2& gy)
{
    float2 k = float2(2.0) / (r * r);
    float2 wn = w / r;
    float f = dot(wn, wn) - 1.0;
    float2 g = (gx * (k.x * w.x)) + (gy * (k.y * w.y));
    float gl = length(g);
    if (!(gl > 0.0))
    {
        return 1.0;
    }
    float2 n = g / float2(gl);
    float2 jn = float2(dot(gx, n), dot(gy, n));
    float hnn = ((k.x * jn.x) * jn.x) + ((k.y * jn.y) * jn.y);
    float disc = (gl * gl) - ((2.0 * hnn) * f);
    float _944;
    if (disc > 0.0)
    {
        _944 = ((-2.0) * f) / (gl + sqrt(disc));
    }
    else
    {
        _944 = (-f) / gl;
    }
    float h = _944;
    if (abs(h) >= 1.5)
    {
        return float(h > 0.0);
    }
    float2 w1 = w + (jn * h);
    float2 g1 = (gx * (k.x * w1.x)) + (gy * (k.y * w1.y));
    float g1l = length(g1);
    float2 n1 = g1 / float2(g1l);
    float2 t1 = float2(-n1.y, n1.x);
    float2 jt = float2(dot(gx, t1), dot(gy, t1));
    float curv = (((k.x * jt.x) * jt.x) + ((k.y * jt.y) * jt.y)) / g1l;
    float param = h * dot(n, n1);
    float2 param_1 = n1;
    float c = halfPlane(param, param_1);
    float2 p0 = n * h;
    float2 inv = float2(1.0) / t1;
    float2 ta = (float2(-0.5) - p0) * inv;
    float2 tb = (float2(0.5) - p0) * inv;
    float2 lo = precise::min(ta, tb);
    float2 hi = precise::max(ta, tb);
    if (abs(t1.x) < 9.9999999747524270787835121154785e-07)
    {
        lo.x = (abs(p0.x) <= 0.5) ? (-4.0) : 4.0;
        hi.x = (abs(p0.x) <= 0.5) ? 4.0 : (-4.0);
    }
    if (abs(t1.y) < 9.9999999747524270787835121154785e-07)
    {
        lo.y = (abs(p0.y) <= 0.5) ? (-4.0) : 4.0;
        hi.y = (abs(p0.y) <= 0.5) ? 4.0 : (-4.0);
    }
    float s0 = precise::max(lo.x, lo.y);
    float s1 = precise::min(hi.x, hi.y);
    if (s1 > s0)
    {
        c -= ((curv * (((s1 * s1) * s1) - ((s0 * s0) * s0))) * 0.16666667163372039794921875);
    }
    return precise::clamp(c, 0.0, 1.0);
}

static inline __attribute__((always_inline))
float coverLocal(thread const Shape& s, thread const float2& rel)
{
    float2 p = float2(((s.inv.x * rel.x) + (s.inv.z * rel.y)) + s.invT.x, ((s.inv.y * rel.x) + (s.inv.w * rel.y)) + s.invT.y);
    float det = (s.inv.x * s.inv.w) - (s.inv.y * s.inv.z);
    float2 l0 = s.rect.xy - p;
    float2 l1 = s.rect.zw - p;
    float2 ex = float2(s.inv.w, -s.inv.y) / float2(det);
    float2 ey = float2(-s.inv.z, s.inv.x) / float2(det);
    float2 v0 = ((ex * l0.x) + (ey * l0.y)) + float2(0.5);
    float2 v1 = ((ex * l1.x) + (ey * l0.y)) + float2(0.5);
    float2 v2 = ((ex * l1.x) + (ey * l1.y)) + float2(0.5);
    float2 v3 = ((ex * l0.x) + (ey * l1.y)) + float2(0.5);
    float2 param = v0;
    float2 param_1 = v1;
    float2 param_2 = v1;
    float2 param_3 = v2;
    float2 param_4 = v2;
    float2 param_5 = v3;
    float2 param_6 = v3;
    float2 param_7 = v0;
    float c = precise::min(abs(((edgeArea(param, param_1) + edgeArea(param_2, param_3)) + edgeArea(param_4, param_5)) + edgeArea(param_6, param_7)), 1.0);
    if (c == 0.0)
    {
        return 0.0;
    }
    float2 gx = s.inv.xz;
    float2 gy = s.inv.yw;
    float _1356;
    float _1372;
    float _1390;
    float _1404;
    for (int i = 0; i < 4; i++)
    {
        float2 r = float2(s.radX[i], s.radY[i]);
        bool _1333 = r.x > 0.0;
        bool _1339;
        if (_1333)
        {
            _1339 = r.y > 0.0;
        }
        else
        {
            _1339 = _1333;
        }
        if (!_1339)
        {
            continue;
        }
        bool right = (i == 1) || (i == 2);
        bool bottom = i >= 2;
        if (right)
        {
            _1356 = s.rect.z - r.x;
        }
        else
        {
            _1356 = s.rect.x + r.x;
        }
        if (bottom)
        {
            _1372 = s.rect.w - r.y;
        }
        else
        {
            _1372 = s.rect.y + r.y;
        }
        float2 w = p - float2(_1356, _1372);
        if (right)
        {
            _1390 = w.x;
        }
        else
        {
            _1390 = -w.x;
        }
        bool _1400 = _1390 > 0.0;
        bool _1415;
        if (_1400)
        {
            if (bottom)
            {
                _1404 = w.y;
            }
            else
            {
                _1404 = -w.y;
            }
            _1415 = _1404 > 0.0;
        }
        else
        {
            _1415 = _1400;
        }
        if (_1415)
        {
            float2 param_8 = w;
            float2 param_9 = r;
            float2 param_10 = gx;
            float2 param_11 = gy;
            c = precise::min(c, arcCover(param_8, param_9, param_10, param_11));
        }
    }
    return c;
}

static inline __attribute__((always_inline))
float outsideUnit(thread const float& ul, thread const float& uh, thread const float& vl, thread const float& vh)
{
    float sh = sqrt((1.0 - vh) * (1.0 + vh));
    float sl = sqrt((1.0 - vl) * (1.0 + vl));
    float a = precise::clamp(sh, ul, uh);
    float b = precise::clamp(sl, ul, uh);
    float area = (vh - vl) * (uh - b);
    if (b > a)
    {
        float half_ = 0.25 * (b - a);
        for (int k = 0; k < 2; k++)
        {
            float mid = a + (((float(k) * 2.0) + 1.0) * half_);
            for (int i = 5; i < 9; i++)
            {
                float u = mid + (half_ * _352[i]);
                float f = sqrt((1.0 - u) * (1.0 + u));
                area += ((((half_ * _372[i]) * (u - sh)) * (u + sh)) / (vh + f));
            }
        }
    }
    return area;
}

static inline __attribute__((always_inline))
float cornerOutside(thread const float2& d, thread const float2& r)
{
    float2 a = precise::max(d, float2(0.0));
    float2 b = precise::min(d + float2(1.0), r);
    bool _415 = a.x < b.x;
    bool _424;
    if (_415)
    {
        _424 = a.y < b.y;
    }
    else
    {
        _424 = _415;
    }
    if (!_424)
    {
        return 0.0;
    }
    float2 lo = precise::clamp((r - b) / r, float2(0.0), float2(1.0));
    float2 hi = precise::clamp((r - a) / r, float2(0.0), float2(1.0));
    if (dot(hi, hi) <= 1.0)
    {
        return 0.0;
    }
    float _460;
    if (lo.y >= lo.x)
    {
        float param = lo.x;
        float param_1 = hi.x;
        float param_2 = lo.y;
        float param_3 = hi.y;
        _460 = outsideUnit(param, param_1, param_2, param_3);
    }
    else
    {
        float param_4 = lo.y;
        float param_5 = hi.y;
        float param_6 = lo.x;
        float param_7 = hi.x;
        _460 = outsideUnit(param_4, param_5, param_6, param_7);
    }
    float o = _460;
    return (o * r.x) * r.y;
}

static inline __attribute__((always_inline))
float coverDevice(thread const Shape& s, thread const float2& px)
{
    float2 over = precise::clamp(precise::min(s.rect.zw, px + float2(1.0)) - precise::max(s.rect.xy, px), float2(0.0), float2(1.0));
    float c = over.x * over.y;
    if (c == 0.0)
    {
        return 0.0;
    }
    float2 d0 = px - s.rect.xy;
    float2 d1 = s.rect.zw - (px + float2(1.0));
    float sub = 0.0;
    if (s.radX.x > 0.0)
    {
        float2 param = d0;
        float2 param_1 = float2(s.radX.x, s.radY.x);
        sub += cornerOutside(param, param_1);
    }
    if (s.radX.y > 0.0)
    {
        float2 param_2 = float2(d1.x, d0.y);
        float2 param_3 = float2(s.radX.y, s.radY.y);
        sub += cornerOutside(param_2, param_3);
    }
    if (s.radX.z > 0.0)
    {
        float2 param_4 = d1;
        float2 param_5 = float2(s.radX.z, s.radY.z);
        sub += cornerOutside(param_4, param_5);
    }
    if (s.radX.w > 0.0)
    {
        float2 param_6 = float2(d0.x, d1.y);
        float2 param_7 = float2(s.radX.w, s.radY.w);
        sub += cornerOutside(param_6, param_7);
    }
    return c - sub;
}

static inline __attribute__((always_inline))
float cover8(thread const Shape& s, thread const bool& local, thread const float2& rel)
{
    float _1435;
    if (local)
    {
        Shape param = s;
        float2 param_1 = rel;
        _1435 = coverLocal(param, param_1);
    }
    else
    {
        Shape param_2 = s;
        float2 param_3 = rel - float2(0.5);
        _1435 = coverDevice(param_2, param_3);
    }
    float param_4 = _1435;
    return to8(param_4);
}

static inline __attribute__((always_inline))
void gauss(thread const float& t, thread float& cdf, thread float& pdf)
{
    float e = exp(((-0.5) * t) * t);
    pdf = 0.398942291736602783203125 * e;
    float k = 1.0 / (1.0 + ((0.3275910913944244384765625 * abs(t)) * 0.707106769084930419921875));
    float tail = ((0.5 * e) * k) * (0.254829585552215576171875 + (k * ((-0.284496724605560302734375) + (k * (1.42141377925872802734375 + (k * ((-1.45315206050872802734375) + (k * 1.0614054203033447265625))))))));
    float _1499;
    if (t > 0.0)
    {
        _1499 = 1.0 - tail;
    }
    else
    {
        _1499 = tail;
    }
    cdf = _1499;
}

static inline __attribute__((always_inline))
float stepAvg(thread const float& p, thread const float& w, thread const float& a, thread const float& s)
{
    float ks = 4.0 * s;
    if ((p + w) <= (a - ks))
    {
        return 0.0;
    }
    if (p >= (a + ks))
    {
        return 1.0;
    }
    float t0 = (p - a) / s;
    float h = w / s;
    float c0;
    float d0;
    if (h < 0.5)
    {
        float tm = t0 + (0.5 * h);
        float param = tm;
        float param_1;
        float param_2;
        gauss(param, param_1, param_2);
        c0 = param_1;
        d0 = param_2;
        return c0 - ((((h * h) * 0.0416666679084300994873046875) * tm) * d0);
    }
    float t1 = t0 + h;
    float param_3 = t0;
    float param_4;
    float param_5;
    gauss(param_3, param_4, param_5);
    c0 = param_4;
    d0 = param_5;
    float param_6 = t1;
    float param_7;
    float param_8;
    gauss(param_6, param_7, param_8);
    float c1 = param_7;
    float d1 = param_8;
    return (((t1 * c1) + d1) - ((t0 * c0) + d0)) / h;
}

static inline __attribute__((always_inline))
float cornerTaken(thread float2& q, const device Edges& edges, const device Instances& instances, thread int& inIndex)
{
    int2 size = int2(((device int*)&instances.items[inIndex].tex)[1u] & 65535, ((device int*)&instances.items[inIndex].tex)[1u] >> 16);
    q = (q + float2(3.5)) * 6.0;
    int2 i = int2(floor(q));
    bool _2266 = any(i < int2(0));
    bool _2274;
    if (!_2266)
    {
        _2274 = any(i >= size);
    }
    else
    {
        _2274 = _2266;
    }
    if (_2274)
    {
        return 0.0;
    }
    q -= float2(i);
    float4 c = edges.items[(((device int*)&instances.items[inIndex].tex)[0u] + (i.y * size.x)) + i.x];
    return mix(mix(c.x, c.y, q.x), mix(c.z, c.w, q.x), q.y);
}

static inline __attribute__((always_inline))
float softShadow(thread const Shape& sh, thread const float2& s, thread const float2& w, thread float2& p, const device Edges& edges, const device Instances& instances, thread int& inIndex)
{
    float4 r = sh.rect;
    float param = p.x;
    float param_1 = w.x;
    float param_2 = r.x;
    float param_3 = s.x;
    float param_4 = p.x;
    float param_5 = w.x;
    float param_6 = r.z;
    float param_7 = s.x;
    float param_8 = p.y;
    float param_9 = w.y;
    float param_10 = r.y;
    float param_11 = s.y;
    float param_12 = p.y;
    float param_13 = w.y;
    float param_14 = r.w;
    float param_15 = s.y;
    float v = (stepAvg(param, param_1, param_2, param_3) - stepAvg(param_4, param_5, param_6, param_7)) * (stepAvg(param_8, param_9, param_10, param_11) - stepAvg(param_12, param_13, param_14, param_15));
    p += (w * 0.5);
    float2 a = (p - r.xy) / s;
    float2 b = (r.zw - p) / s;
    float2 param_16 = a;
    float _2396 = cornerTaken(param_16, edges, instances, inIndex);
    float2 param_17 = float2(b.x, a.y);
    float _2404 = cornerTaken(param_17, edges, instances, inIndex);
    float2 param_18 = b;
    float _2408 = cornerTaken(param_18, edges, instances, inIndex);
    float2 param_19 = float2(a.x, b.y);
    float _2416 = cornerTaken(param_19, edges, instances, inIndex);
    return (((v - _2396) - _2404) - _2408) - _2416;
}

static inline __attribute__((always_inline))
float interval(thread const float& p, thread const float& w, thread const float& a, thread const float& b, thread const float& s)
{
    float param = p;
    float param_1 = w;
    float param_2 = precise::min(a, b);
    float param_3 = s;
    float param_4 = p;
    float param_5 = w;
    float param_6 = precise::max(a, b);
    float param_7 = s;
    return stepAvg(param, param_1, param_2, param_3) - stepAvg(param_4, param_5, param_6, param_7);
}

static inline __attribute__((always_inline))
float densAvg(thread const float& p, thread const float& w, thread const float& v, thread const float& s)
{
    float ks = 4.0 * s;
    bool _1612 = (p + w) <= (v - ks);
    bool _1621;
    if (!_1612)
    {
        _1621 = p >= (v + ks);
    }
    else
    {
        _1621 = _1612;
    }
    if (_1621)
    {
        return 0.0;
    }
    float t0 = (p - v) / s;
    float h = w / s;
    float c0;
    float d0;
    if (h < 0.5)
    {
        float tm = t0 + (0.5 * h);
        float param = tm;
        float param_1;
        float param_2;
        gauss(param, param_1, param_2);
        c0 = param_1;
        d0 = param_2;
        return (d0 / s) * (1.0 + (((h * h) * 0.0416666679084300994873046875) * ((tm * tm) - 1.0)));
    }
    float param_3 = t0;
    float param_4;
    float param_5;
    gauss(param_3, param_4, param_5);
    c0 = param_4;
    d0 = param_5;
    float param_6 = t0 + h;
    float param_7;
    float param_8;
    gauss(param_6, param_7, param_8);
    float c1 = param_7;
    float d1 = param_8;
    return (c1 - c0) / w;
}

static inline __attribute__((always_inline))
float piece(thread const float& pu, thread const float& wu, thread const float& su, thread const float& pv, thread const float& wv, thread const float& sv, thread const float& lo, thread const float& hi, thread const float& c1, thread const float& r1, thread const float& c2, thread const float& gr2, thread const float& edge)
{
    float a = precise::max(lo, pu - (4.0 * su));
    float b = precise::min(hi, (pu + wu) + (4.0 * su));
    if (!(a < b))
    {
        return 0.0;
    }
    float n = precise::clamp(ceil((b - a) / (2.0 * su)), 1.0, 6.0);
    float ph = (b - a) / n;
    int first = 5;
    int last = 9;
    if (ph <= (0.5 * su))
    {
        first = 0;
        last = 2;
    }
    else
    {
        if (ph <= su)
        {
            first = 2;
            last = 5;
        }
    }
    float half_ = 0.5 * ph;
    float sum = 0.0;
    for (float k = 0.0; k < n; k += 1.0)
    {
        float mid = a + ((k + 0.5) * ph);
        for (int i = first; i < last; i++)
        {
            float u = mid + (half_ * _352[i]);
            float param = pu;
            float param_1 = wu;
            float param_2 = u;
            float param_3 = su;
            float dn = densAvg(param, param_1, param_2, param_3);
            if (dn != 0.0)
            {
                float q = precise::clamp(abs(u - c1) / r1, 0.0, 1.0);
                float arc = c2 + (gr2 * sqrt((1.0 - q) * (1.0 + q)));
                float param_4 = pv;
                float param_5 = wv;
                float param_6 = edge;
                float param_7 = arc;
                float param_8 = sv;
                sum += (((half_ * _372[i]) * dn) * interval(param_4, param_5, param_6, param_7, param_8));
            }
        }
    }
    return sum;
}

static inline __attribute__((always_inline))
float blurred(thread const Shape& sh, thread const float2& s, thread const float2& w, thread const float2& p)
{
    float4 r = sh.rect;
    float param = p.x;
    float param_1 = w.x;
    float param_2 = r.x;
    float param_3 = s.x;
    float param_4 = p.x;
    float param_5 = w.x;
    float param_6 = r.z;
    float param_7 = s.x;
    float fx = stepAvg(param, param_1, param_2, param_3) - stepAvg(param_4, param_5, param_6, param_7);
    if (fx == 0.0)
    {
        return 0.0;
    }
    float param_8 = p.y;
    float param_9 = w.y;
    float param_10 = r.y;
    float param_11 = s.y;
    float param_12 = p.y;
    float param_13 = w.y;
    float param_14 = r.w;
    float param_15 = s.y;
    float fy = stepAvg(param_8, param_9, param_10, param_11) - stepAvg(param_12, param_13, param_14, param_15);
    float v = fx * fy;
    float2 reach = (s * 4.0) + w;
    float _1992;
    float _2002;
    for (int i = 0; i < 4; i++)
    {
        float2 rad = float2(sh.radX[i], sh.radY[i]);
        bool _1963 = rad.x > 0.0;
        bool _1969;
        if (_1963)
        {
            _1969 = rad.y > 0.0;
        }
        else
        {
            _1969 = _1963;
        }
        if (!_1969)
        {
            continue;
        }
        bool right = (i == 1) || (i == 2);
        bool bottom = i >= 2;
        float2 g = float2(right ? 1.0 : (-1.0), bottom ? 1.0 : (-1.0));
        if (right)
        {
            _1992 = r.z;
        }
        else
        {
            _1992 = r.x;
        }
        if (bottom)
        {
            _2002 = r.w;
        }
        else
        {
            _2002 = r.y;
        }
        float2 box = float2(_1992, _2002);
        float2 c = box - (g * rad);
        float2 zlo = precise::min(box, c) - reach;
        float2 zhi = precise::max(box, c) + reach;
        bool _2037 = (p.x + w.x) <= zlo.x;
        bool _2046;
        if (!_2037)
        {
            _2046 = p.x >= zhi.x;
        }
        else
        {
            _2046 = _2037;
        }
        bool _2058;
        if (!_2046)
        {
            _2058 = (p.y + w.y) <= zlo.y;
        }
        else
        {
            _2058 = _2046;
        }
        bool _2067;
        if (!_2058)
        {
            _2067 = p.y >= zhi.y;
        }
        else
        {
            _2067 = _2058;
        }
        if (_2067)
        {
            continue;
        }
        float2 nr = rad / s;
        float2 split = c + ((g * rad) * (nr / float2(length(nr))));
        float param_16 = p.x;
        float param_17 = w.x;
        float param_18 = box.x;
        float param_19 = split.x;
        float param_20 = s.x;
        float param_21 = p.y;
        float param_22 = w.y;
        float param_23 = box.y;
        float param_24 = split.y;
        float param_25 = s.y;
        float d = interval(param_16, param_17, param_18, param_19, param_20) * interval(param_21, param_22, param_23, param_24, param_25);
        float param_26 = p.x;
        float param_27 = w.x;
        float param_28 = s.x;
        float param_29 = p.y;
        float param_30 = w.y;
        float param_31 = s.y;
        float param_32 = precise::min(split.x, c.x);
        float param_33 = precise::max(split.x, c.x);
        float param_34 = c.x;
        float param_35 = rad.x;
        float param_36 = c.y;
        float param_37 = g.y * rad.y;
        float param_38 = box.y;
        d += piece(param_26, param_27, param_28, param_29, param_30, param_31, param_32, param_33, param_34, param_35, param_36, param_37, param_38);
        float param_39 = p.y;
        float param_40 = w.y;
        float param_41 = s.y;
        float param_42 = p.x;
        float param_43 = w.x;
        float param_44 = s.x;
        float param_45 = precise::min(split.y, c.y);
        float param_46 = precise::max(split.y, c.y);
        float param_47 = c.y;
        float param_48 = rad.y;
        float param_49 = c.x;
        float param_50 = g.x * rad.x;
        float param_51 = box.x;
        d += piece(param_39, param_40, param_41, param_42, param_43, param_44, param_45, param_46, param_47, param_48, param_49, param_50, param_51);
        v -= d;
    }
    return v;
}

static inline __attribute__((always_inline))
float mul8(thread const float& a, thread const float& b)
{
    return floor(((a * b) / 255.0) + 0.5);
}

static inline __attribute__((always_inline))
float spreadT(thread const float& t, thread const uint& spread)
{
    if (spread == 2u)
    {
        return t - floor(t);
    }
    if (spread == 1u)
    {
        float u = t - (2.0 * floor(t * 0.5));
        float _2539;
        if (u > 1.0)
        {
            _2539 = 2.0 - u;
        }
        else
        {
            _2539 = u;
        }
        return _2539;
    }
    return t;
}

static inline __attribute__((always_inline))
float4 rampColor(thread const float& t, const device Instances& instances, thread int& inIndex, const device RampSegments& segments, texture2d<float> ramps)
{
    if (!(t >= ((device float*)&instances.items[inIndex].paint3)[1u]))
    {
        return unpack_unorm4x8_to_float(((device uint*)&instances.items[inIndex].head)[2u]);
    }
    if (t >= ((device float*)&instances.items[inIndex].paint3)[2u])
    {
        return unpack_unorm4x8_to_float(((device uint*)&instances.items[inIndex].head)[3u]);
    }
    uint row = ((device uint*)&instances.items[inIndex].head)[1u];
    uint n = ((device uint*)&instances.items[inIndex].head)[0u] >> 16u;
    uint k = 0u;
    for (;;)
    {
        bool _2466 = (k + 1u) < n;
        bool _2481;
        if (_2466)
        {
            _2481 = t >= ((device float*)&segments.items[(row + k) + 1u])[0u];
        }
        else
        {
            _2481 = _2466;
        }
        if (_2481)
        {
            k++;
            continue;
        }
        else
        {
            break;
        }
    }
    float4 seg = segments.items[row + k];
    int i = clamp(int(((t - seg.x) * seg.y) + 0.5), 0, 255);
    return ramps.read(uint2(int2(i, int(row + k))), 0);
}

static inline __attribute__((always_inline))
int yuvSample(thread const int2& p, thread const int& mask, texture2d<float> image)
{
    int2 b = int2((image.read(uint2(p), 0).xy * 255.0) + float2(0.5));
    return (b.x | (b.y << 8)) & mask;
}

static inline __attribute__((always_inline))
int yuvChroma(thread const int2& at, thread const int2& c0, thread const int2& c1, thread const int2& w0, thread const int2& w1, thread const int& mask, texture2d<float> image)
{
    int2 param = at + c0;
    int param_1 = mask;
    int s = w0.y * yuvSample(param, param_1, image);
    if (w1.y != 0)
    {
        int2 param_2 = at + int2(c0.x, c1.y);
        int param_3 = mask;
        s += (w1.y * yuvSample(param_2, param_3, image));
    }
    s *= w0.x;
    if (w1.x != 0)
    {
        int2 param_4 = at + int2(c1.x, c0.y);
        int param_5 = mask;
        int t = w0.y * yuvSample(param_4, param_5, image);
        if (w1.y != 0)
        {
            int2 param_6 = at + c1;
            int param_7 = mask;
            t += (w1.y * yuvSample(param_6, param_7, image));
        }
        s += (w1.x * t);
    }
    return s;
}

static inline __attribute__((always_inline))
uint4 yuvTexel(thread int2& p, const device Instances& instances, thread int& inIndex, texture2d<float> image)
{
    int4 dims = int4(instances.items[inIndex].blur.rect);
    int4 lay = int4(instances.items[inIndex].blur.radX);
    int4 k0 = int4(instances.items[inIndex].blur.radY);
    int3 k1 = int3(instances.items[inIndex].blur.inv.xyz);
    p = clamp(p, int2(0), dims.xy - int2(1));
    int2 param = p;
    int param_1 = lay.w;
    int t = (k0.x * (yuvSample(param, param_1, image) - k1.y)) + 524288;
    if ((lay.z & 4) != 0)
    {
        uint v = uint(clamp(t >> 20, 0, 255));
        return uint4(v, v, v, 255u);
    }
    int2 c0 = p;
    int2 w1 = int2(0);
    int2 q = (int2(2) * p) - int2(1);
    if ((lay.z & 1) != 0)
    {
        c0.x = q.x >> 2;
        w1.x = q.x & 3;
    }
    if ((lay.z & 2) != 0)
    {
        c0.y = q.y >> 2;
        w1.y = q.y & 3;
    }
    int2 c1 = min((c0 + int2(1)), (dims.zw - int2(1)));
    c0 = max(c0, int2(0));
    int2 w0 = int2(4) - w1;
    int off = 16 * k1.z;
    int2 param_2 = int2(0, dims.y);
    int2 param_3 = c0;
    int2 param_4 = c1;
    int2 param_5 = w0;
    int2 param_6 = w1;
    int param_7 = lay.w;
    int u = yuvChroma(param_2, param_3, param_4, param_5, param_6, param_7, image) - off;
    int2 param_8 = lay.xy;
    int2 param_9 = c0;
    int2 param_10 = c1;
    int2 param_11 = w0;
    int2 param_12 = w1;
    int param_13 = lay.w;
    int v_1 = yuvChroma(param_8, param_9, param_10, param_11, param_12, param_13, image) - off;
    int3 rgb = int3(t + (k0.y * v_1), (t - (k0.z * u)) - (k0.w * v_1), t + (k1.x * u)) >> int3(20);
    return uint4(uint3(clamp(rgb, int3(0), int3(255))), 255u);
}

static inline __attribute__((always_inline))
uint4 texel8(thread const int2& p, thread const int2& size, texture2d<float> image)
{
    return uint4((image.read(uint2(clamp(p, int2(0), size - int2(1))), 0) * 255.0) + float4(0.5));
}

static inline __attribute__((always_inline))
float4 imageColor(thread const float2& uv, thread const float2& rel, thread const uint& flags, thread const bool& nearest, const device Instances& instances, thread int& inIndex, texture2d<float> image)
{
    bool _3001 = (flags & 524288u) != 0u;
    bool _3008;
    if (_3001)
    {
        _3008 = (flags & 65536u) == 0u;
    }
    else
    {
        _3008 = _3001;
    }
    bool yuv = _3008;
    int2 _3011;
    if (yuv)
    {
        _3011 = int2(instances.items[inIndex].blur.rect.xy);
    }
    else
    {
        _3011 = int2(image.get_width(), image.get_height());
    }
    int2 size = _3011;
    int2 i;
    uint2 wj;
    uint2 wi;
    int2 j;
    if ((flags & 65536u) == 0u)
    {
        float2 lo = instances.items[inIndex].paint2.xz;
        float2 hi = instances.items[inIndex].paint2.yw;
        if (nearest)
        {
            int2 p = clamp(int2(precise::clamp(floor(uv), lo, hi)), int2(0), size - int2(1));
            float4 _3054;
            if (yuv)
            {
                int2 param = p;
                uint4 _3059 = yuvTexel(param, instances, inIndex, image);
                _3054 = float4(_3059) / float4(255.0);
            }
            else
            {
                _3054 = image.read(uint2(p), 0);
            }
            return _3054;
        }
        float2 f = floor(precise::clamp(uv - float2(0.5), lo, hi) * 256.0);
        i = int2(f) >> int2(8);
        wj = uint2(int2(f) & int2(255));
        wi = uint2(256u) - wj;
        j = i + int2((wj.x == 0u) ? 0 : 1, (wj.y == 0u) ? 0 : 1);
    }
    else
    {
        float2 rest = float2(spvFAdd(spvFAdd(spvFMul(((device float*)&instances.items[inIndex].paint0)[3u], rel.x), spvFMul(((device float*)&instances.items[inIndex].paint2)[0u], rel.y)), ((device float*)&instances.items[inIndex].paint2)[1u]), spvFAdd(spvFAdd(spvFMul(((device float*)&instances.items[inIndex].paint1)[3u], rel.x), spvFMul(((device float*)&instances.items[inIndex].paint2)[2u], rel.y)), ((device float*)&instances.items[inIndex].paint2)[3u]));
        float2 whole = precise::clamp(floor(uv), float2(-2097152.0), float2(2097152.0));
        float2 part = spvFSub(uv, whole);
        float2 f_1 = floor(spvFAdd(part, rest) * 256.0);
        f_1 = precise::clamp(f_1, float2(-536870912.0), float2(536870912.0));
        i = (int2(whole) * int2(256)) + int2(f_1);
        uint2 _3180;
        if (nearest)
        {
            _3180 = uint2(0u);
        }
        else
        {
            _3180 = uint2(i & int2(255));
        }
        wj = _3180;
        wi = uint2(256u) - wj;
        i = i >> int2(8);
        bool2 rep = bool2((flags & 131072u) != 0u, (flags & 262144u) != 0u);
        if (rep.x)
        {
            i.x = int(uint(max((i.x + size.x), 0)) % uint(size.x));
        }
        if (rep.y)
        {
            i.y = int(uint(max((i.y + size.y), 0)) % uint(size.y));
        }
        j = i + int2(1);
        bool _3253;
        if (rep.x)
        {
            _3253 = j.x == size.x;
        }
        else
        {
            _3253 = rep.x;
        }
        int _3254;
        if (_3253)
        {
            _3254 = 0;
        }
        else
        {
            _3254 = j.x;
        }
        j.x = _3254;
        bool _3271;
        if (rep.y)
        {
            _3271 = j.y == size.y;
        }
        else
        {
            _3271 = rep.y;
        }
        int _3272;
        if (_3271)
        {
            _3272 = 0;
        }
        else
        {
            _3272 = j.y;
        }
        j.y = _3272;
        bool _3282 = i.x >= 0;
        bool _3290;
        if (_3282)
        {
            _3290 = i.x < size.x;
        }
        else
        {
            _3290 = _3282;
        }
        uint _3291;
        if (_3290)
        {
            _3291 = wi.x;
        }
        else
        {
            _3291 = 0u;
        }
        wi.x = _3291;
        bool _3301 = i.y >= 0;
        bool _3309;
        if (_3301)
        {
            _3309 = i.y < size.y;
        }
        else
        {
            _3309 = _3301;
        }
        uint _3310;
        if (_3309)
        {
            _3310 = wi.y;
        }
        else
        {
            _3310 = 0u;
        }
        wi.y = _3310;
        bool _3320 = j.x >= 0;
        bool _3328;
        if (_3320)
        {
            _3328 = j.x < size.x;
        }
        else
        {
            _3328 = _3320;
        }
        uint _3329;
        if (_3328)
        {
            _3329 = wj.x;
        }
        else
        {
            _3329 = 0u;
        }
        wj.x = _3329;
        bool _3339 = j.y >= 0;
        bool _3347;
        if (_3339)
        {
            _3347 = j.y < size.y;
        }
        else
        {
            _3347 = _3339;
        }
        uint _3348;
        if (_3347)
        {
            _3348 = wj.y;
        }
        else
        {
            _3348 = 0u;
        }
        wj.y = _3348;
    }
    if (yuv)
    {
        int2 param_1 = i;
        uint4 _3363 = yuvTexel(param_1, instances, inIndex, image);
        uint4 sum = _3363 * uint4(wi.x * wi.y);
        if (wj.x != 0u)
        {
            int2 param_2 = int2(j.x, i.y);
            uint4 _3382 = yuvTexel(param_2, instances, inIndex, image);
            sum += (_3382 * uint4(wj.x * wi.y));
        }
        if (wj.y != 0u)
        {
            int2 param_3 = int2(i.x, j.y);
            uint4 _3403 = yuvTexel(param_3, instances, inIndex, image);
            sum += (_3403 * uint4(wi.x * wj.y));
            if (wj.x != 0u)
            {
                int2 param_4 = j;
                uint4 _3420 = yuvTexel(param_4, instances, inIndex, image);
                sum += (_3420 * uint4(wj.x * wj.y));
            }
        }
        return float4((sum + uint4(32768u)) >> uint4(int4(16))) / float4(255.0);
    }
    if (all(wj == uint2(0u)) && all(wi == uint2(256u)))
    {
        int2 param_5 = i;
        int2 param_6 = size;
        return float4(texel8(param_5, param_6, image)) / float4(255.0);
    }
    int2 param_7 = i;
    int2 param_8 = size;
    int2 param_9 = int2(j.x, i.y);
    int2 param_10 = size;
    int2 param_11 = int2(i.x, j.y);
    int2 param_12 = size;
    int2 param_13 = j;
    int2 param_14 = size;
    uint4 sum_1 = (((texel8(param_7, param_8, image) * uint4(wi.x * wi.y)) + (texel8(param_9, param_10, image) * uint4(wj.x * wi.y))) + (texel8(param_11, param_12, image) * uint4(wi.x * wj.y))) + (texel8(param_13, param_14, image) * uint4(wj.x * wj.y));
    return float4((sum_1 + uint4(32768u)) >> uint4(int4(16))) / float4(255.0);
}

static inline __attribute__((always_inline))
float focalT(thread const float& u, thread const float& v, thread bool& ok, const device Instances& instances, thread int& inIndex)
{
    float dx = ((device float*)&instances.items[inIndex].paint2)[0u];
    float dy = ((device float*)&instances.items[inIndex].paint2)[1u];
    float dr = ((device float*)&instances.items[inIndex].paint2)[2u];
    float r0 = ((device float*)&instances.items[inIndex].paint2)[3u];
    float qa = ((device float*)&instances.items[inIndex].paint3)[0u];
    float b = ((u * dx) + (v * dy)) + (r0 * dr);
    float c = ((u * u) + (v * v)) - (r0 * r0);
    if (qa == 0.0)
    {
        if (b == 0.0)
        {
            ok = false;
            return 0.0;
        }
        float t = c / (2.0 * b);
        ok = ((t * dr) + r0) >= 0.0;
        return t;
    }
    float disc = (b * b) - (qa * c);
    if (!(disc >= 0.0))
    {
        ok = false;
        return 0.0;
    }
    float _2636;
    if (b < 0.0)
    {
        _2636 = -sqrt(disc);
    }
    else
    {
        _2636 = sqrt(disc);
    }
    float q = b + _2636;
    float t1 = 0.0;
    float t2 = 0.0;
    if (q != 0.0)
    {
        t1 = q / qa;
        t2 = c / q;
    }
    float hi = precise::max(t1, t2);
    float lo = precise::min(t1, t2);
    if (((hi * dr) + r0) >= 0.0)
    {
        ok = true;
        return hi;
    }
    ok = ((lo * dr) + r0) >= 0.0;
    return lo;
}

static inline __attribute__((always_inline))
float4 paintColor(thread const float2& rel, thread const int2& px, const device Instances& instances, thread int& inIndex, const device RampSegments& segments, texture2d<float> ramps, texture2d<float> image, texture2d_array<float> sprites)
{
    uint kind = (flagsOf(instances, inIndex) >> 5u) & 7u;
    if (kind == 0u)
    {
        return unpack_unorm4x8_to_float(((device uint*)&instances.items[inIndex].head)[2u]);
    }
    if (kind == 7u)
    {
        int3 _3588 = int3(px + instances.items[inIndex].tex.xy, int(((device float*)&instances.items[inIndex].origin)[2u]));
        return sprites.read(uint2(_3588.xy), uint(_3588.z), 0);
    }
    uint spread = (flagsOf(instances, inIndex) >> 8u) & 3u;
    float p = spvFAdd(spvFAdd(spvFMul(((device float*)&instances.items[inIndex].paint0)[0u], rel.x), spvFMul(((device float*)&instances.items[inIndex].paint0)[1u], rel.y)), ((device float*)&instances.items[inIndex].paint0)[2u]);
    if (kind == 1u)
    {
        float param = p;
        uint param_1 = spread;
        float param_2 = spreadT(param, param_1);
        return rampColor(param_2, instances, inIndex, segments, ramps);
    }
    float q = spvFAdd(spvFAdd(spvFMul(((device float*)&instances.items[inIndex].paint1)[0u], rel.x), spvFMul(((device float*)&instances.items[inIndex].paint1)[1u], rel.y)), ((device float*)&instances.items[inIndex].paint1)[2u]);
    if ((kind == 5u) || (kind == 6u))
    {
        float2 param_3 = float2(p, q);
        float2 param_4 = rel;
        uint param_5 = flagsOf(instances, inIndex);
        bool param_6 = kind == 6u;
        return imageColor(param_3, param_4, param_5, param_6, instances, inIndex, image);
    }
    if (kind == 2u)
    {
        float param_7 = sqrt((p * p) + (q * q));
        uint param_8 = spread;
        float param_9 = spreadT(param_7, param_8);
        return rampColor(param_9, instances, inIndex, segments, ramps);
    }
    if (kind == 3u)
    {
        float t = (precise::atan2(p, -q) * 0.15915493667125701904296875) - ((device float*)&instances.items[inIndex].paint0)[3u];
        float param_10 = t - floor(t);
        return rampColor(param_10, instances, inIndex, segments, ramps);
    }
    float param_11 = p;
    float param_12 = q;
    bool param_13;
    float _3714 = focalT(param_11, param_12, param_13, instances, inIndex);
    bool ok = param_13;
    float t_1 = _3714;
    if (!ok)
    {
        return float4(0.0);
    }
    float param_14 = t_1;
    uint param_15 = spread;
    float param_16 = spreadT(param_14, param_15);
    return rampColor(param_16, instances, inIndex, segments, ramps);
}

static inline __attribute__((always_inline))
int imul8(thread const int& a, thread const int& b)
{
    int t = (a * b) + 128;
    return (t + (t >> 8)) >> 8;
}

static inline __attribute__((always_inline))
int4 porterDuff(thread const uint& mode, thread const int4& s, thread const int4& d)
{
    uint m = 1u << mode;
    int _3739;
    if ((m & 655360u) != 0u)
    {
        _3739 = d.w;
    }
    else
    {
        int _3749;
        if ((m & 43253760u) != 0u)
        {
            _3749 = 255 - d.w;
        }
        else
        {
            _3749 = ((m & 16777216u) != 0u) ? 255 : 0;
        }
        _3739 = _3749;
    }
    int fa = _3739;
    int _3768;
    if ((m & 10485760u) != 0u)
    {
        _3768 = s.w;
    }
    else
    {
        int _3778;
        if ((m & 38273024u) != 0u)
        {
            _3778 = 255 - s.w;
        }
        else
        {
            _3778 = ((m & 1048576u) != 0u) ? 255 : 0;
        }
        _3768 = _3778;
    }
    int fb = _3768;
    return (((s * int4(fa)) + (d * int4(fb))) + int4(127)) / int4(255);
}

static inline __attribute__((always_inline))
int rdiv255(thread const int& v)
{
    return (v + 127) / 255;
}

static inline __attribute__((always_inline))
int hardLight(thread const int& s, thread const int& sa, thread const int& d, thread const int& da)
{
    int _3838;
    if ((2 * s) <= sa)
    {
        _3838 = (2 * s) * d;
    }
    else
    {
        _3838 = (sa * da) - ((2 * (da - d)) * (sa - s));
    }
    return _3838;
}

static inline __attribute__((always_inline))
int chan8(thread const int& v, thread const int& a)
{
    int param = max(v, 0);
    return min(rdiv255(param), a);
}

static inline __attribute__((always_inline))
float sat(thread const float3& c)
{
    return precise::max(c.x, precise::max(c.y, c.z)) - precise::min(c.x, precise::min(c.y, c.z));
}

static inline __attribute__((always_inline))
float3 setSat(thread const float3& c, thread const float& s)
{
    float mn = precise::min(c.x, precise::min(c.y, c.z));
    float mx = precise::max(c.x, precise::max(c.y, c.z));
    float3 _4000;
    if (mx > mn)
    {
        _4000 = ((c - float3(mn)) * s) / float3(mx - mn);
    }
    else
    {
        _4000 = float3(0.0);
    }
    return _4000;
}

static inline __attribute__((always_inline))
float lum(thread const float3& c)
{
    return ((0.300000011920928955078125 * c.x) + (0.589999973773956298828125 * c.y)) + (0.10999999940395355224609375 * c.z);
}

static inline __attribute__((always_inline))
float3 setLum(thread float3& c, thread float& l)
{
    float3 param = c;
    c += float3(l - lum(param));
    float3 param_1 = c;
    l = lum(param_1);
    float n = precise::min(c.x, precise::min(c.y, c.z));
    float x = precise::max(c.x, precise::max(c.y, c.z));
    bool _3907 = n < 0.0;
    bool _3914;
    if (_3907)
    {
        _3914 = (l - n) != 0.0;
    }
    else
    {
        _3914 = _3907;
    }
    if (_3914)
    {
        c = float3(l) + (((c - float3(l)) * l) / float3(l - n));
    }
    bool _3932 = x > 1.0;
    bool _3939;
    if (_3932)
    {
        _3939 = (x - l) != 0.0;
    }
    else
    {
        _3939 = _3932;
    }
    if (_3939)
    {
        c = float3(l) + (((c - float3(l)) * (1.0 - l)) / float3(x - l));
    }
    return c;
}

static inline __attribute__((always_inline))
int4 blendPixel(thread const uint& mode, thread const int4& s, thread const int4& d)
{
    if (mode > 16u)
    {
        uint param = mode;
        int4 param_1 = s;
        int4 param_2 = d;
        return porterDuff(param, param_1, param_2);
    }
    if (mode == 16u)
    {
        return min((s + d), int4(255));
    }
    if (s.w == 0)
    {
        return d;
    }
    if (d.w == 0)
    {
        return s;
    }
    int sa = s.w;
    int da = d.w;
    int param_3 = (255 * (sa + da)) - (sa * da);
    int a = rdiv255(param_3);
    int4 o = int4(0, 0, 0, a);
    bool exact = (((mode <= 5u) || (mode == 8u)) || (mode == 10u)) || (mode == 11u);
    if (exact)
    {
        int v;
        for (int c = 0; c < 3; c++)
        {
            int sc = s[c];
            int dc = d[c];
            if (mode == 1u)
            {
                v = ((sc * (255 - da)) + (dc * (255 - sa))) + (sc * dc);
            }
            else
            {
                if (mode == 2u)
                {
                    v = (255 * (sc + dc)) - (sc * dc);
                }
                else
                {
                    if (mode == 3u)
                    {
                        int param_4 = dc;
                        int param_5 = da;
                        int param_6 = sc;
                        int param_7 = sa;
                        v = ((sc * (255 - da)) + (dc * (255 - sa))) + hardLight(param_4, param_5, param_6, param_7);
                    }
                    else
                    {
                        if (mode == 8u)
                        {
                            int param_8 = sc;
                            int param_9 = sa;
                            int param_10 = dc;
                            int param_11 = da;
                            v = ((sc * (255 - da)) + (dc * (255 - sa))) + hardLight(param_8, param_9, param_10, param_11);
                        }
                        else
                        {
                            if (mode == 4u)
                            {
                                v = (255 * (sc + dc)) - max((sc * da), (dc * sa));
                            }
                            else
                            {
                                if (mode == 5u)
                                {
                                    v = (255 * (sc + dc)) - min((sc * da), (dc * sa));
                                }
                                else
                                {
                                    if (mode == 10u)
                                    {
                                        v = (255 * (sc + dc)) - (2 * min((sc * da), (dc * sa)));
                                    }
                                    else
                                    {
                                        v = (255 * (sc + dc)) - ((2 * sc) * dc);
                                    }
                                }
                            }
                        }
                    }
                }
            }
            int param_12 = v;
            int param_13 = a;
            o[c] = chan8(param_12, param_13);
        }
        return o;
    }
    float fsa = float(sa) / 255.0;
    float fda = float(da) / 255.0;
    float3 ps = float3(s.xyz) / float3(255.0);
    float3 pd = float3(d.xyz) / float3(255.0);
    float3 cs = float3(1.0);
    float3 cb = float3(1.0);
    for (int c_1 = 0; c_1 < 3; c_1++)
    {
        if (s[c_1] < sa)
        {
            cs[c_1] = float(s[c_1]) / float(sa);
        }
        if (d[c_1] < da)
        {
            cb[c_1] = float(d[c_1]) / float(da);
        }
    }
    float3 bl = float3(0.0);
    if (mode == 6u)
    {
        float _4344;
        float _4352;
        for (int c_2 = 0; c_2 < 3; c_2++)
        {
            if (cb[c_2] == 0.0)
            {
                _4344 = 0.0;
            }
            else
            {
                if (cs[c_2] >= 1.0)
                {
                    _4352 = 1.0;
                }
                else
                {
                    _4352 = precise::min(1.0, cb[c_2] / (1.0 - cs[c_2]));
                }
                _4344 = _4352;
            }
            bl[c_2] = _4344;
        }
    }
    else
    {
        if (mode == 7u)
        {
            float _4388;
            float _4396;
            for (int c_3 = 0; c_3 < 3; c_3++)
            {
                if (cb[c_3] >= 1.0)
                {
                    _4388 = 1.0;
                }
                else
                {
                    if (cs[c_3] <= 0.0)
                    {
                        _4396 = 0.0;
                    }
                    else
                    {
                        _4396 = 1.0 - precise::min(1.0, (1.0 - cb[c_3]) / cs[c_3]);
                    }
                    _4388 = _4396;
                }
                bl[c_3] = _4388;
            }
        }
        else
        {
            if (mode == 9u)
            {
                float _4456;
                for (int c_4 = 0; c_4 < 3; c_4++)
                {
                    float b = cb[c_4];
                    float f = cs[c_4];
                    if (f <= 0.5)
                    {
                        bl[c_4] = b - (((1.0 - (2.0 * f)) * b) * (1.0 - b));
                    }
                    else
                    {
                        if (b <= 0.25)
                        {
                            _4456 = ((((16.0 * b) - 12.0) * b) + 4.0) * b;
                        }
                        else
                        {
                            _4456 = sqrt(b);
                        }
                        float dd = _4456;
                        bl[c_4] = b + (((2.0 * f) - 1.0) * (dd - b));
                    }
                }
            }
            else
            {
                if (mode == 12u)
                {
                    float3 param_14 = cb;
                    float3 param_15 = cs;
                    float param_16 = sat(param_14);
                    float3 param_17 = cb;
                    float3 param_18 = setSat(param_15, param_16);
                    float param_19 = lum(param_17);
                    float3 _4504 = setLum(param_18, param_19);
                    bl = _4504;
                }
                else
                {
                    if (mode == 13u)
                    {
                        float3 param_20 = cs;
                        float3 param_21 = cb;
                        float param_22 = sat(param_20);
                        float3 param_23 = cb;
                        float3 param_24 = setSat(param_21, param_22);
                        float param_25 = lum(param_23);
                        float3 _4523 = setLum(param_24, param_25);
                        bl = _4523;
                    }
                    else
                    {
                        if (mode == 14u)
                        {
                            float3 param_26 = cb;
                            float3 param_27 = cs;
                            float param_28 = lum(param_26);
                            float3 _4536 = setLum(param_27, param_28);
                            bl = _4536;
                        }
                        else
                        {
                            float3 param_29 = cs;
                            float3 param_30 = cb;
                            float param_31 = lum(param_29);
                            float3 _4544 = setLum(param_30, param_31);
                            bl = _4544;
                        }
                    }
                }
            }
        }
    }
    float3 v_1 = ((ps * (1.0 - fda)) + (pd * (1.0 - fsa))) + (bl * (fsa * fda));
    int3 _4572 = min(int3(floor((precise::clamp(v_1, float3(0.0), float3(1.0)) * 255.0) + float3(0.5))), int3(a));
    o.x = _4572.x;
    o.y = _4572.y;
    o.z = _4572.z;
    return o;
}

fragment main0_out main0(main0_in in [[stage_in]], const device Instances& instances [[buffer(0)]], constant Target& target [[buffer(7)]], const device RampSegments& segments [[buffer(1)]], const device Edges& edges [[buffer(6)]], texture2d<float> image [[texture(0)]], texture2d<float> layerMask [[texture(1)]], texture2d<float> ramps [[texture(5)]], texture2d<float> backdrop [[texture(2)]], texture2d_array<float> coverage [[texture(3)]], texture2d_array<float> sprites [[texture(4)]], float4 gl_FragCoord [[position]])
{
    main0_out out = {};
    uint flags = flagsOf(instances, in.inIndex);
    float2 center = gl_FragCoord.xy + target.origin;
    float2 rel = center - instances.items[in.inIndex].origin.xy;
    int2 px = int2(floor(center));
    uint kind = flags & 3u;
    float cov;
    if ((flags & 16384u) != 0u)
    {
        cov = 255.0;
    }
    else
    {
        if (kind == 3u)
        {
            if ((flags & 4u) != 0u)
            {
                bool _4633 = any(center < instances.items[in.inIndex].bounds.xy);
                bool _4644;
                if (!_4633)
                {
                    _4644 = any(center > instances.items[in.inIndex].bounds.zw);
                }
                else
                {
                    _4644 = _4633;
                }
                if (_4644)
                {
                    discard_fragment();
                    return out;
                }
                int param = ((device int*)&instances.items[in.inIndex].tex)[0u];
                int param_1 = ((device int*)&instances.items[in.inIndex].tex)[1u];
                float2 param_2 = rel - float2(0.5);
                cov = edgeCover(param, param_1, param_2, edges);
            }
            else
            {
                int3 _4676 = int3(px + instances.items[in.inIndex].tex.xy, int(((device float*)&instances.items[in.inIndex].origin)[2u]));
                cov = floor((coverage.read(uint2(_4676.xy), uint(_4676.z), 0).x * 255.0) + 0.5);
            }
        }
        else
        {
            Shape param_3;
            param_3.rect = instances.items[in.inIndex].shape.rect;
            param_3.radX = instances.items[in.inIndex].shape.radX;
            param_3.radY = instances.items[in.inIndex].shape.radY;
            param_3.inv = instances.items[in.inIndex].shape.inv;
            param_3.invT = instances.items[in.inIndex].shape.invT;
            bool param_4 = (flags & 4u) != 0u;
            float2 param_5 = rel;
            cov = cover8(param_3, param_4, param_5);
            if (kind != 0u)
            {
                float _4714;
                if (kind == 2u)
                {
                    _4714 = cov;
                }
                else
                {
                    _4714 = 255.0 - cov;
                }
                float box = _4714;
                if (box == 0.0)
                {
                    discard_fragment();
                    return out;
                }
                uint mode = (flags >> 10u) & 3u;
                float v = 0.0;
                if (mode == 0u)
                {
                    float2 w = instances.items[in.inIndex].sigma.zw;
                    float2 p = float2(((((device float*)&instances.items[in.inIndex].blur.inv)[0u] * rel.x) + (((device float*)&instances.items[in.inIndex].blur.inv)[2u] * rel.y)) + ((device float*)&instances.items[in.inIndex].blur.invT)[0u], ((((device float*)&instances.items[in.inIndex].blur.inv)[1u] * rel.x) + (((device float*)&instances.items[in.inIndex].blur.inv)[3u] * rel.y)) + ((device float*)&instances.items[in.inIndex].blur.invT)[1u]) - (w * 0.5);
                    if ((flags & 65536u) != 0u)
                    {
                        Shape param_6;
                        param_6.rect = instances.items[in.inIndex].blur.rect;
                        param_6.radX = instances.items[in.inIndex].blur.radX;
                        param_6.radY = instances.items[in.inIndex].blur.radY;
                        param_6.inv = instances.items[in.inIndex].blur.inv;
                        param_6.invT = instances.items[in.inIndex].blur.invT;
                        float2 param_7 = instances.items[in.inIndex].sigma.xy;
                        float2 param_8 = w;
                        float2 param_9 = p;
                        float _4808 = softShadow(param_6, param_7, param_8, param_9, edges, instances, in.inIndex);
                        v = _4808;
                    }
                    else
                    {
                        Shape param_10;
                        param_10.rect = instances.items[in.inIndex].blur.rect;
                        param_10.radX = instances.items[in.inIndex].blur.radX;
                        param_10.radY = instances.items[in.inIndex].blur.radY;
                        param_10.inv = instances.items[in.inIndex].blur.inv;
                        param_10.invT = instances.items[in.inIndex].blur.invT;
                        float2 param_11 = instances.items[in.inIndex].sigma.xy;
                        float2 param_12 = w;
                        float2 param_13 = p;
                        v = blurred(param_10, param_11, param_12, param_13);
                    }
                    v = precise::clamp(v, 0.0, 1.0);
                }
                else
                {
                    if (mode != 3u)
                    {
                        Shape param_14;
                        param_14.rect = instances.items[in.inIndex].blur.rect;
                        param_14.radX = instances.items[in.inIndex].blur.radX;
                        param_14.radY = instances.items[in.inIndex].blur.radY;
                        param_14.inv = instances.items[in.inIndex].blur.inv;
                        param_14.invT = instances.items[in.inIndex].blur.invT;
                        bool param_15 = mode == 2u;
                        float2 param_16 = rel;
                        v = cover8(param_14, param_15, param_16) / 255.0;
                    }
                }
                float _4864;
                if (kind == 2u)
                {
                    _4864 = 1.0 - v;
                }
                else
                {
                    _4864 = v;
                }
                cov = floor((_4864 * box) + 0.5);
            }
        }
    }
    if (((flags >> 5u) & 7u) == 7u)
    {
        float param_17 = cov;
        float param_18 = float(((device uint*)&instances.items[in.inIndex].head)[2u] >> uint(24));
        cov = mul8(param_17, param_18);
    }
    uint clip = (flags >> 3u) & 3u;
    if (clip != 0u)
    {
        Shape param_19;
        param_19.rect = instances.items[in.inIndex].clip.rect;
        param_19.radX = instances.items[in.inIndex].clip.radX;
        param_19.radY = instances.items[in.inIndex].clip.radY;
        param_19.inv = instances.items[in.inIndex].clip.inv;
        param_19.invT = instances.items[in.inIndex].clip.invT;
        bool param_20 = clip == 2u;
        float2 param_21 = rel;
        float param_22 = cov;
        float param_23 = cover8(param_19, param_20, param_21);
        cov = mul8(param_22, param_23);
    }
    if ((flags & 4096u) != 0u)
    {
        int3 _4944 = int3(px + instances.items[in.inIndex].tex.zw, int(((device float*)&instances.items[in.inIndex].origin)[3u]));
        float param_24 = cov;
        float param_25 = floor((coverage.read(uint2(_4944.xy), uint(_4944.z), 0).x * 255.0) + 0.5);
        cov = mul8(param_24, param_25);
    }
    if ((flags & 40960u) == 32768u)
    {
        float param_26 = cov;
        float param_27 = float(((device uint*)&instances.items[in.inIndex].head)[1u] & 255u);
        cov = mul8(param_26, param_27);
    }
    if (cov == 0.0)
    {
        discard_fragment();
        return out;
    }
    if ((flags & 8192u) == 0u)
    {
        float2 param_28 = rel;
        int2 param_29 = px;
        out.outColor = paintColor(param_28, param_29, instances, in.inIndex, segments, ramps, image, sprites) * (cov / 255.0);
        return out;
    }
    uint lp = ((device uint*)&instances.items[in.inIndex].head)[1u];
    int op = int(lp & 255u);
    uint mode_1 = (lp >> uint(8)) & 255u;
    uint maskKind = (lp >> uint(16)) & 255u;
    int4 s = int4(0);
    if (op != 0)
    {
        s = int4((image.read(uint2((px + instances.items[in.inIndex].tex.xy)), 0) * 255.0) + float4(0.5));
    }
    int k = op;
    if (maskKind != 0u)
    {
        uint4 m = uint4((layerMask.read(uint2((px + int2(instances.items[in.inIndex].paint1.xy))), 0) * 255.0) + float4(0.5));
        uint _5052;
        if (maskKind == 2u)
        {
            _5052 = ((((13933u * m.x) + (46871u * m.y)) + (4732u * m.z)) + 32768u) >> uint(16);
        }
        else
        {
            _5052 = m.w;
        }
        uint mc = _5052;
        int param_30 = k;
        int param_31 = int(mc);
        k = imul8(param_30, param_31);
    }
    int c = int(cov);
    if (mode_1 == 0u)
    {
        if ((lp >> uint(24)) != 0u)
        {
            int param_32 = s.x;
            int param_33 = k;
            int param_34 = s.y;
            int param_35 = k;
            int param_36 = s.z;
            int param_37 = k;
            int param_38 = s.w;
            int param_39 = k;
            s = int4(imul8(param_32, param_33), imul8(param_34, param_35), imul8(param_36, param_37), imul8(param_38, param_39));
        }
        else
        {
            int param_40 = k;
            int param_41 = c;
            c = imul8(param_40, param_41);
        }
        bool _5125 = c == 0;
        bool _5132;
        if (!_5125)
        {
            _5132 = s.w == 0;
        }
        else
        {
            _5132 = _5125;
        }
        if (_5132)
        {
            discard_fragment();
            return out;
        }
        out.outColor = float4(s) * (float(c) / 65025.0);
        return out;
    }
    if (k != 255)
    {
        int param_42 = s.x;
        int param_43 = k;
        int param_44 = s.y;
        int param_45 = k;
        int param_46 = s.z;
        int param_47 = k;
        int param_48 = s.w;
        int param_49 = k;
        s = int4(imul8(param_42, param_43), imul8(param_44, param_45), imul8(param_46, param_47), imul8(param_48, param_49));
    }
    bool _5175 = s.w == 0;
    bool _5184;
    if (_5175)
    {
        _5184 = all(s.xyz == int3(0));
    }
    else
    {
        _5184 = _5175;
    }
    bool _5192;
    if (_5184)
    {
        _5192 = ((1u << mode_1) & 27656192u) == 0u;
    }
    else
    {
        _5192 = _5184;
    }
    if (_5192)
    {
        discard_fragment();
        return out;
    }
    int4 d = int4((backdrop.read(uint2((px + int2(instances.items[in.inIndex].paint1.zw))), 0) * 255.0) + float4(0.5));
    uint param_50 = mode_1;
    int4 param_51 = s;
    int4 param_52 = d;
    int4 r = blendPixel(param_50, param_51, param_52);
    out.outColor = float4((((r * int4(c)) + (d * int4(255 - c))) + int4(127)) / int4(255)) / float4(255.0);
    return out;
}

