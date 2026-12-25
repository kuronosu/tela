// The WGSL of quad.frag, for WebGPU (webgpu_js.go). The two are kept equal
// function by function, in the same order and with the same names: a change
// in one is made in the other, and TestCompare runs on both. Read the
// comments there; the ones here only say what WGSL needs otherwise:
//
//   - out parameters are results, and a condition that may divide by zero or
//     read what is not there is an if, since select evaluates both sides;
//   - after a discard the invocation goes on, so it returns;
//   - there is no `precise`: a compiler may only fuse or reorder where the
//     result is at least as accurate.
//
// Texels are loaded by their coordinates, never sampled, so nothing here
// needs derivatives or uniform control flow.

struct Shape {
    rect: vec4f,
    radX: vec4f,
    radY: vec4f,
    inv: vec4f,
    invT: vec4f,
}

struct Instance {
    bounds: vec4f,
    head: vec4u,
    paint0: vec4f,
    paint1: vec4f,
    paint2: vec4f,
    paint3: vec4f,
    shape: Shape,
    clip: Shape,
    blur: Shape,
    sigma: vec4f,
    origin: vec4f,
    tex: vec4i,
}

struct Target {
    scale: vec2f,
    origin: vec2f,
}

@group(0) @binding(0) var<storage, read> instances: array<Instance>;
@group(0) @binding(1) var<storage, read> segments: array<vec4f>;
@group(0) @binding(2) var ramps: texture_2d<f32>;
@group(0) @binding(3) var coverage: texture_2d_array<f32>;
@group(0) @binding(4) var sprites: texture_2d_array<f32>;
@group(0) @binding(6) var<storage, read> edges: array<vec4f>;
@group(0) @binding(7) var<uniform> tgt: Target;
@group(1) @binding(0) var image: texture_2d<f32>;
@group(1) @binding(1) var layerMask: texture_2d<f32>;
@group(1) @binding(2) var backdrop: texture_2d<f32>;

// The index of the instance being drawn: instances[it] is quad.frag's IT.
var<private> it: u32;

const KIND_MASK = 3u;
const KIND_OUTER = 1u;
const KIND_INSET = 2u;
const KIND_ATLAS = 3u;
const SHAPE_LOCAL = 4u;
const CLIP_SHIFT = 3u;
const PAINT_SHIFT = 5u;
const SPREAD_SHIFT = 8u;
const BLUR_SHIFT = 10u;
const CLIP_MASK = 4096u;
const LAYER = 8192u;
const FULL = 16384u;
const OPACITY = 32768u;
const SEGMENTS_SHIFT = 16u;
const PATTERN = 65536u;
const REPEAT_X = 131072u;
const REPEAT_Y = 262144u;
const YUV = 524288u;
const SHADOW_TABLE = 65536u;

const PAINT_IMAGE = 5u;
const PAINT_NEAREST = 6u;
const PAINT_SPRITE = 7u;

// ---------------------------------------------------------------------------
// Coverage
// ---------------------------------------------------------------------------

fn to8(c: f32) -> f32 {
    return floor(clamp(c, 0.0, 1.0) * 255.0 + 0.5);
}

fn mul8(a: f32, b: f32) -> f32 {
    return floor(a * b / 255.0 + 0.5);
}

const GL_X = array<f32, 9>(
    -0.5773502691896257, 0.5773502691896257,
    -0.7745966692414834, 0.0, 0.7745966692414834,
    -0.8611363115940526, -0.3399810435848563, 0.3399810435848563, 0.8611363115940526);
const GL_W = array<f32, 9>(
    1.0, 1.0,
    0.5555555555555556, 0.8888888888888888, 0.5555555555555556,
    0.3478548451374538, 0.6521451548625461, 0.6521451548625461, 0.3478548451374538);

fn outsideUnit(ul: f32, uh: f32, vl: f32, vh: f32) -> f32 {
    let sh = sqrt((1.0 - vh) * (1.0 + vh));
    let sl = sqrt((1.0 - vl) * (1.0 + vl));
    let a = clamp(sh, ul, uh);
    let b = clamp(sl, ul, uh);
    var area = (vh - vl) * (uh - b);
    if (b > a) {
        let half_ = 0.25 * (b - a);
        for (var k = 0; k < 2; k++) {
            let mid = a + (f32(k) * 2.0 + 1.0) * half_;
            for (var i = 5; i < 9; i++) {
                let u = mid + half_ * GL_X[i];
                let f = sqrt((1.0 - u) * (1.0 + u));
                area += half_ * GL_W[i] * (u - sh) * (u + sh) / (vh + f);
            }
        }
    }
    return area;
}

fn cornerOutside(d: vec2f, r: vec2f) -> f32 {
    let a = max(d, vec2f());
    let b = min(d + 1.0, r);
    if (!(a.x < b.x && a.y < b.y)) {
        return 0.0;
    }
    let lo = clamp((r - b) / r, vec2f(), vec2f(1.0));
    let hi = clamp((r - a) / r, vec2f(), vec2f(1.0));
    if (dot(hi, hi) <= 1.0) {
        return 0.0;
    }
    var o: f32;
    if (lo.y >= lo.x) {
        o = outsideUnit(lo.x, hi.x, lo.y, hi.y);
    } else {
        o = outsideUnit(lo.y, hi.y, lo.x, hi.x);
    }
    return o * r.x * r.y;
}

fn coverDevice(s: Shape, px: vec2f) -> f32 {
    let over = clamp(min(s.rect.zw, px + 1.0) - max(s.rect.xy, px), vec2f(), vec2f(1.0));
    let c = over.x * over.y;
    if (c == 0.0) {
        return 0.0;
    }
    let d0 = px - s.rect.xy;
    let d1 = s.rect.zw - (px + 1.0);
    var sub = 0.0;
    if (s.radX.x > 0.0) { sub += cornerOutside(d0, vec2f(s.radX.x, s.radY.x)); }
    if (s.radX.y > 0.0) { sub += cornerOutside(vec2f(d1.x, d0.y), vec2f(s.radX.y, s.radY.y)); }
    if (s.radX.z > 0.0) { sub += cornerOutside(d1, vec2f(s.radX.z, s.radY.z)); }
    if (s.radX.w > 0.0) { sub += cornerOutside(vec2f(d0.x, d1.y), vec2f(s.radX.w, s.radY.w)); }
    return c - sub;
}

fn halfPlane(s: f32, n: vec2f) -> f32 {
    let a = abs(n);
    let hi = max(a.x, a.y);
    let lo = min(a.x, a.y);
    let h1 = 0.5 * (hi - lo);
    let h2 = 0.5 * (hi + lo);
    let t = abs(s);
    var c: f32;
    if (t >= h2) {
        c = 0.0;
    } else if (t <= h1) {
        c = 0.5 - t / hi;
    } else {
        let e = h2 - t;
        c = e * e / (2.0 * lo * hi);
    }
    return select(c, 1.0 - c, s >= 0.0);
}

fn clampAvg(a: f32, b: f32) -> f32 {
    let lo = min(a, b);
    let hi = max(a, b);
    if (hi <= 0.0) {
        return 0.0;
    }
    if (lo >= 1.0) {
        return 1.0;
    }
    if (hi - lo < 1e-4) {
        return clamp(0.5 * (lo + hi), 0.0, 1.0);
    }
    let gl = select(0.5 * lo * lo, 0.0, lo <= 0.0);
    let gh = select(0.5 * hi * hi, hi - 0.5, hi >= 1.0);
    return (gh - gl) / (hi - lo);
}

fn edgeArea(a: vec2f, b: vec2f) -> f32 {
    let ya = clamp(a.y, 0.0, 1.0);
    let yb = clamp(b.y, 0.0, 1.0);
    if (ya == yb) {
        return 0.0;
    }
    let slope = (b.x - a.x) / (b.y - a.y);
    let xa = a.x + (ya - a.y) * slope;
    let xb = a.x + (yb - a.y) * slope;
    return (yb - ya) * clampAvg(1.0 - xa, 1.0 - xb);
}

fn edgeCover(first: i32, count: i32, px: vec2f) -> f32 {
    var a = 0.0;
    for (var i = first; i < first + count; i++) {
        let e = edges[i];
        a += edgeArea(e.xy - px, e.zw - px);
    }
    return to8(min(abs(a), 1.0));
}

fn arcCover(w: vec2f, r: vec2f, gx: vec2f, gy: vec2f) -> f32 {
    let k = 2.0 / (r * r);
    let wn = w / r;
    let f = dot(wn, wn) - 1.0;
    let g = k.x * w.x * gx + k.y * w.y * gy;
    let gl = length(g);
    if (!(gl > 0.0)) {
        return 1.0;
    }
    let n = g / gl;
    let jn = vec2f(dot(gx, n), dot(gy, n));
    let hnn = k.x * jn.x * jn.x + k.y * jn.y * jn.y;
    let disc = gl * gl - 2.0 * hnn * f;
    var h: f32;
    if (disc > 0.0) {
        h = -2.0 * f / (gl + sqrt(disc));
    } else {
        h = -f / gl;
    }
    if (abs(h) >= 1.5) {
        return select(0.0, 1.0, h > 0.0);
    }
    let w1 = w + h * jn;
    let g1 = k.x * w1.x * gx + k.y * w1.y * gy;
    let g1l = length(g1);
    let n1 = g1 / g1l;
    let t1 = vec2f(-n1.y, n1.x);
    let jt = vec2f(dot(gx, t1), dot(gy, t1));
    let curv = (k.x * jt.x * jt.x + k.y * jt.y * jt.y) / g1l;
    var c = halfPlane(h * dot(n, n1), n1);
    let p0 = h * n;
    let inv = 1.0 / t1;
    let ta = (-0.5 - p0) * inv;
    let tb = (0.5 - p0) * inv;
    var lo = min(ta, tb);
    var hi = max(ta, tb);
    if (abs(t1.x) < 1e-6) {
        lo.x = select(4.0, -4.0, abs(p0.x) <= 0.5);
        hi.x = select(-4.0, 4.0, abs(p0.x) <= 0.5);
    }
    if (abs(t1.y) < 1e-6) {
        lo.y = select(4.0, -4.0, abs(p0.y) <= 0.5);
        hi.y = select(-4.0, 4.0, abs(p0.y) <= 0.5);
    }
    let s0 = max(lo.x, lo.y);
    let s1 = min(hi.x, hi.y);
    if (s1 > s0) {
        c -= curv * (s1 * s1 * s1 - s0 * s0 * s0) * (1.0 / 6.0);
    }
    return clamp(c, 0.0, 1.0);
}

fn coverLocal(s: Shape, rel: vec2f) -> f32 {
    let p = vec2f(s.inv.x * rel.x + s.inv.z * rel.y + s.invT.x,
                  s.inv.y * rel.x + s.inv.w * rel.y + s.invT.y);
    let det = s.inv.x * s.inv.w - s.inv.y * s.inv.z;
    let l0 = s.rect.xy - p;
    let l1 = s.rect.zw - p;
    let ex = vec2f(s.inv.w, -s.inv.y) / det;
    let ey = vec2f(-s.inv.z, s.inv.x) / det;
    let v0 = l0.x * ex + l0.y * ey + 0.5;
    let v1 = l1.x * ex + l0.y * ey + 0.5;
    let v2 = l1.x * ex + l1.y * ey + 0.5;
    let v3 = l0.x * ex + l1.y * ey + 0.5;
    var c = min(abs(edgeArea(v0, v1) + edgeArea(v1, v2) + edgeArea(v2, v3) + edgeArea(v3, v0)), 1.0);
    if (c == 0.0) {
        return 0.0;
    }
    let gx = s.inv.xz;
    let gy = s.inv.yw;
    // Indexing a parameter's vectors needs a variable in some compilers.
    var radX = s.radX;
    var radY = s.radY;
    for (var i = 0; i < 4; i++) {
        let r = vec2f(radX[i], radY[i]);
        if (!(r.x > 0.0 && r.y > 0.0)) {
            continue;
        }
        let right = i == 1 || i == 2;
        let bottom = i >= 2;
        let w = p - vec2f(select(s.rect.x + r.x, s.rect.z - r.x, right), select(s.rect.y + r.y, s.rect.w - r.y, bottom));
        if (select(-w.x, w.x, right) > 0.0 && select(-w.y, w.y, bottom) > 0.0) {
            c = min(c, arcCover(w, r, gx, gy));
        }
    }
    return c;
}

fn cover8(s: Shape, local: bool, rel: vec2f) -> f32 {
    if (local) {
        return to8(coverLocal(s, rel));
    }
    return to8(coverDevice(s, rel - 0.5));
}

// ---------------------------------------------------------------------------
// Shadows (raster/shadow.go)
// ---------------------------------------------------------------------------

const SHADOW_K = 4.0;
const PANEL_LEN = 2.0;
const MAX_PANELS = 6.0;
const INV_SQRT_2PI = 0.3989422804014327;
const TABLE_BEFORE = 3.5;
const TABLE_STEPS = 6.0;

// gauss returns the CDF in x and the density in y.
fn gauss(t: f32) -> vec2f {
    let e = exp(-0.5 * t * t);
    let pdf = INV_SQRT_2PI * e;
    let k = 1.0 / (1.0 + 0.3275911 * abs(t) * 0.7071067811865476);
    let tail = 0.5 * e * k * (0.254829592 + k * (-0.284496736 + k * (1.421413741 + k * (-1.453152027 + k * 1.061405429))));
    return vec2f(select(tail, 1.0 - tail, t > 0.0), pdf);
}

fn stepAvg(p: f32, w: f32, a: f32, s: f32) -> f32 {
    let ks = SHADOW_K * s;
    if (p + w <= a - ks) {
        return 0.0;
    }
    if (p >= a + ks) {
        return 1.0;
    }
    let t0 = (p - a) / s;
    let h = w / s;
    if (h < 0.5) {
        let tm = t0 + 0.5 * h;
        let g = gauss(tm);
        return g.x - h * h * (1.0 / 24.0) * tm * g.y;
    }
    let t1 = t0 + h;
    let g0 = gauss(t0);
    let g1 = gauss(t1);
    return ((t1 * g1.x + g1.y) - (t0 * g0.x + g0.y)) / h;
}

fn densAvg(p: f32, w: f32, v: f32, s: f32) -> f32 {
    let ks = SHADOW_K * s;
    if (p + w <= v - ks || p >= v + ks) {
        return 0.0;
    }
    let t0 = (p - v) / s;
    let h = w / s;
    if (h < 0.5) {
        let tm = t0 + 0.5 * h;
        return gauss(tm).y / s * (1.0 + h * h * (1.0 / 24.0) * (tm * tm - 1.0));
    }
    return (gauss(t0 + h).x - gauss(t0).x) / w;
}

fn interval(p: f32, w: f32, a: f32, b: f32, s: f32) -> f32 {
    return stepAvg(p, w, min(a, b), s) - stepAvg(p, w, max(a, b), s);
}

fn piece(pu: f32, wu: f32, su: f32, pv: f32, wv: f32, sv: f32,
         lo: f32, hi: f32, c1: f32, r1: f32, c2: f32, gr2: f32, edge: f32) -> f32 {
    let a = max(lo, pu - SHADOW_K * su);
    let b = min(hi, pu + wu + SHADOW_K * su);
    if (!(a < b)) {
        return 0.0;
    }
    let n = clamp(ceil((b - a) / (PANEL_LEN * su)), 1.0, MAX_PANELS);
    let ph = (b - a) / n;
    var first = 5;
    var last = 9;
    if (ph <= 0.5 * su) {
        first = 0;
        last = 2;
    } else if (ph <= su) {
        first = 2;
        last = 5;
    }
    let half_ = 0.5 * ph;
    var sum = 0.0;
    for (var k = 0.0; k < n; k += 1.0) {
        let mid = a + (k + 0.5) * ph;
        for (var i = first; i < last; i++) {
            let u = mid + half_ * GL_X[i];
            let dn = densAvg(pu, wu, u, su);
            if (dn != 0.0) {
                let q = clamp(abs(u - c1) / r1, 0.0, 1.0);
                let arc = c2 + gr2 * sqrt((1.0 - q) * (1.0 + q));
                sum += half_ * GL_W[i] * dn * interval(pv, wv, edge, arc, sv);
            }
        }
    }
    return sum;
}

fn blurred(sh: Shape, s: vec2f, w: vec2f, p: vec2f) -> f32 {
    let r = sh.rect;
    let fx = stepAvg(p.x, w.x, r.x, s.x) - stepAvg(p.x, w.x, r.z, s.x);
    if (fx == 0.0) {
        return 0.0;
    }
    let fy = stepAvg(p.y, w.y, r.y, s.y) - stepAvg(p.y, w.y, r.w, s.y);
    var v = fx * fy;
    let reach = SHADOW_K * s + w;
    var radX = sh.radX;
    var radY = sh.radY;
    for (var i = 0; i < 4; i++) {
        let rad = vec2f(radX[i], radY[i]);
        if (!(rad.x > 0.0 && rad.y > 0.0)) {
            continue;
        }
        let right = i == 1 || i == 2;
        let bottom = i >= 2;
        let g = vec2f(select(-1.0, 1.0, right), select(-1.0, 1.0, bottom));
        let box = vec2f(select(r.x, r.z, right), select(r.y, r.w, bottom));
        let c = box - g * rad;
        let zlo = min(box, c) - reach;
        let zhi = max(box, c) + reach;
        if (p.x + w.x <= zlo.x || p.x >= zhi.x || p.y + w.y <= zlo.y || p.y >= zhi.y) {
            continue;
        }
        let nr = rad / s;
        let split = c + g * rad * (nr / length(nr));
        var d = interval(p.x, w.x, box.x, split.x, s.x) * interval(p.y, w.y, box.y, split.y, s.y);
        d += piece(p.x, w.x, s.x, p.y, w.y, s.y, min(split.x, c.x), max(split.x, c.x), c.x, rad.x, c.y, g.y * rad.y, box.y);
        d += piece(p.y, w.y, s.y, p.x, w.x, s.x, min(split.y, c.y), max(split.y, c.y), c.y, rad.y, c.x, g.x * rad.x, box.x);
        v -= d;
    }
    return v;
}

fn cornerTaken(at: vec2f) -> f32 {
    let size = vec2i(instances[it].tex.y & 65535, instances[it].tex.y >> 16u);
    let q = (at + TABLE_BEFORE) * TABLE_STEPS;
    let i = vec2i(floor(q));
    if (any(i < vec2i(0)) || any(i >= size)) {
        return 0.0;
    }
    let f = q - vec2f(i);
    let c = edges[instances[it].tex.x + i.y * size.x + i.x];
    return mix(mix(c.x, c.y, f.x), mix(c.z, c.w, f.x), f.y);
}

fn softShadow(sh: Shape, s: vec2f, w: vec2f, p: vec2f) -> f32 {
    let r = sh.rect;
    let v = (stepAvg(p.x, w.x, r.x, s.x) - stepAvg(p.x, w.x, r.z, s.x)) *
            (stepAvg(p.y, w.y, r.y, s.y) - stepAvg(p.y, w.y, r.w, s.y));
    let q = p + 0.5 * w;
    let a = (q - r.xy) / s;
    let b = (r.zw - q) / s;
    return v - cornerTaken(a) - cornerTaken(vec2f(b.x, a.y)) - cornerTaken(b) - cornerTaken(vec2f(a.x, b.y));
}

// ---------------------------------------------------------------------------
// Paints (raster/gradient.go)
// ---------------------------------------------------------------------------

fn rampColor(t: f32) -> vec4f {
    if (!(t >= instances[it].paint3.y)) {
        return unpack4x8unorm(instances[it].head.z);
    }
    if (t >= instances[it].paint3.z) {
        return unpack4x8unorm(instances[it].head.w);
    }
    let row = instances[it].head.y;
    let n = instances[it].head.x >> SEGMENTS_SHIFT;
    var k = 0u;
    while (k + 1u < n && t >= segments[row + k + 1u].x) {
        k++;
    }
    let seg = segments[row + k];
    let i = clamp(i32((t - seg.x) * seg.y + 0.5), 0, 255);
    return textureLoad(ramps, vec2i(i, i32(row + k)), 0);
}

fn spreadT(t: f32, spread: u32) -> f32 {
    if (spread == 2u) {
        return t - floor(t);
    }
    if (spread == 1u) {
        let u = t - 2.0 * floor(t * 0.5);
        return select(u, 2.0 - u, u > 1.0);
    }
    return t;
}

struct FocalT {
    t: f32,
    ok: bool,
}

fn focalT(u: f32, v: f32) -> FocalT {
    let dx = instances[it].paint2.x;
    let dy = instances[it].paint2.y;
    let dr = instances[it].paint2.z;
    let r0 = instances[it].paint2.w;
    let qa = instances[it].paint3.x;
    let b = u * dx + v * dy + r0 * dr;
    let c = u * u + v * v - r0 * r0;
    if (qa == 0.0) {
        if (b == 0.0) {
            return FocalT(0.0, false);
        }
        let t = c / (2.0 * b);
        return FocalT(t, t * dr + r0 >= 0.0);
    }
    let disc = b * b - qa * c;
    if (!(disc >= 0.0)) {
        return FocalT(0.0, false);
    }
    let q = b + select(sqrt(disc), -sqrt(disc), b < 0.0);
    var t1 = 0.0;
    var t2 = 0.0;
    if (q != 0.0) {
        t1 = q / qa;
        t2 = c / q;
    }
    let hi = max(t1, t2);
    let lo = min(t1, t2);
    if (hi * dr + r0 >= 0.0) {
        return FocalT(hi, true);
    }
    return FocalT(lo, lo * dr + r0 >= 0.0);
}

fn texel8(p: vec2i, size: vec2i) -> vec4u {
    return vec4u(textureLoad(image, clamp(p, vec2i(), size - 1), 0) * 255.0 + 0.5);
}

fn yuvSample(p: vec2i, mask: i32) -> i32 {
    let b = vec2i(textureLoad(image, p, 0).rg * 255.0 + 0.5);
    return (b.x | (b.y << 8u)) & mask;
}

fn yuvChroma(at: vec2i, c0: vec2i, c1: vec2i, w0: vec2i, w1: vec2i, mask: i32) -> i32 {
    var s = w0.y * yuvSample(at + c0, mask);
    if (w1.y != 0) {
        s += w1.y * yuvSample(at + vec2i(c0.x, c1.y), mask);
    }
    s *= w0.x;
    if (w1.x != 0) {
        var t = w0.y * yuvSample(at + vec2i(c1.x, c0.y), mask);
        if (w1.y != 0) {
            t += w1.y * yuvSample(at + c1, mask);
        }
        s += w1.x * t;
    }
    return s;
}

fn yuvTexel(at: vec2i) -> vec4u {
    let dims = vec4i(instances[it].blur.rect);
    let lay = vec4i(instances[it].blur.radX);
    let k0 = vec4i(instances[it].blur.radY);
    let k1 = vec3i(instances[it].blur.inv.xyz);
    let p = clamp(at, vec2i(), dims.xy - 1);
    let t = k0.x * (yuvSample(p, lay.w) - k1.y) + 524288;
    if ((lay.z & 4) != 0) {
        let v = u32(clamp(t >> 20u, 0, 255));
        return vec4u(v, v, v, 255u);
    }
    var c0 = p;
    var w1 = vec2i();
    let q = 2 * p - 1;
    if ((lay.z & 1) != 0) {
        c0.x = q.x >> 2u;
        w1.x = q.x & 3;
    }
    if ((lay.z & 2) != 0) {
        c0.y = q.y >> 2u;
        w1.y = q.y & 3;
    }
    let c1 = min(c0 + 1, dims.zw - 1);
    c0 = max(c0, vec2i());
    let w0 = 4 - w1;
    let off = 16 * k1.z;
    let u = yuvChroma(vec2i(0, dims.y), c0, c1, w0, w1, lay.w) - off;
    let v = yuvChroma(lay.xy, c0, c1, w0, w1, lay.w) - off;
    let rgb = vec3i(t + k0.y * v, t - k0.z * u - k0.w * v, t + k1.x * u) >> vec3u(20u);
    return vec4u(vec3u(clamp(rgb, vec3i(), vec3i(255))), 255u);
}

fn imageColor(uv: vec2f, rel: vec2f, flags: u32, nearest: bool) -> vec4f {
    let yuv = (flags & YUV) != 0u && (flags & PATTERN) == 0u;
    var size = vec2i(textureDimensions(image));
    if (yuv) {
        size = vec2i(instances[it].blur.rect.xy);
    }
    var i: vec2i;
    var j: vec2i;
    var wi: vec2u;
    var wj: vec2u;
    if ((flags & PATTERN) == 0u) {
        let lo = instances[it].paint2.xz;
        let hi = instances[it].paint2.yw;
        if (nearest) {
            let p = clamp(vec2i(clamp(floor(uv), lo, hi)), vec2i(), size - 1);
            if (yuv) {
                return vec4f(yuvTexel(p)) / 255.0;
            }
            return textureLoad(image, p, 0);
        }
        let f = floor(clamp(uv - 0.5, lo, hi) * 256.0);
        i = vec2i(f) >> vec2u(8u);
        wj = vec2u(vec2i(f) & vec2i(255));
        wi = 256u - wj;
        j = i + select(vec2i(1), vec2i(), wj == vec2u());
    } else {
        // perf and accuracy: `precise` in quad.frag.
        let rest = vec2f(instances[it].paint0.w * rel.x + instances[it].paint2.x * rel.y + instances[it].paint2.y,
                         instances[it].paint1.w * rel.x + instances[it].paint2.z * rel.y + instances[it].paint2.w);
        let whole = clamp(floor(uv), vec2f(-2097152.0), vec2f(2097152.0));
        let part = uv - whole;
        var f = floor((part + rest) * 256.0);
        f = clamp(f, vec2f(-536870912.0), vec2f(536870912.0));
        i = vec2i(whole) * 256 + vec2i(f);
        wj = select(vec2u(i & vec2i(255)), vec2u(), nearest);
        wi = 256u - wj;
        i = i >> vec2u(8u);
        let repX = (flags & REPEAT_X) != 0u;
        let repY = (flags & REPEAT_Y) != 0u;
        if (repX) {
            i.x = i32(u32(max(i.x + size.x, 0)) % u32(size.x));
        }
        if (repY) {
            i.y = i32(u32(max(i.y + size.y, 0)) % u32(size.y));
        }
        j = i + 1;
        j.x = select(j.x, 0, repX && j.x == size.x);
        j.y = select(j.y, 0, repY && j.y == size.y);
        wi.x = select(0u, wi.x, i.x >= 0 && i.x < size.x);
        wi.y = select(0u, wi.y, i.y >= 0 && i.y < size.y);
        wj.x = select(0u, wj.x, j.x >= 0 && j.x < size.x);
        wj.y = select(0u, wj.y, j.y >= 0 && j.y < size.y);
    }
    if (yuv) {
        var sum = yuvTexel(i) * (wi.x * wi.y);
        if (wj.x != 0u) {
            sum += yuvTexel(vec2i(j.x, i.y)) * (wj.x * wi.y);
        }
        if (wj.y != 0u) {
            sum += yuvTexel(vec2i(i.x, j.y)) * (wi.x * wj.y);
            if (wj.x != 0u) {
                sum += yuvTexel(j) * (wj.x * wj.y);
            }
        }
        return vec4f((sum + 32768u) >> vec4u(16u)) / 255.0;
    }
    if (all(wj == vec2u(0u)) && all(wi == vec2u(256u))) {
        return vec4f(texel8(i, size)) / 255.0;
    }
    let sum = texel8(i, size) * (wi.x * wi.y)
            + texel8(vec2i(j.x, i.y), size) * (wj.x * wi.y)
            + texel8(vec2i(i.x, j.y), size) * (wi.x * wj.y)
            + texel8(j, size) * (wj.x * wj.y);
    return vec4f((sum + 32768u) >> vec4u(16u)) / 255.0;
}

// flagsOf returns the flags of the instance (quad.frag knows some of them).
fn flagsOf() -> u32 {
    return instances[it].head.x;
}

fn paintColor(rel: vec2f, px: vec2i) -> vec4f {
    let kind = (flagsOf() >> PAINT_SHIFT) & 7u;
    if (kind == 0u) {
        return unpack4x8unorm(instances[it].head.z);
    }
    if (kind == PAINT_SPRITE) {
        return textureLoad(sprites, px + instances[it].tex.xy, i32(instances[it].origin.z), 0);
    }
    let spread = (flagsOf() >> SPREAD_SHIFT) & 3u;
    let p = instances[it].paint0.x * rel.x + instances[it].paint0.y * rel.y + instances[it].paint0.z;
    if (kind == 1u) {
        return rampColor(spreadT(p, spread));
    }
    let q = instances[it].paint1.x * rel.x + instances[it].paint1.y * rel.y + instances[it].paint1.z;
    if (kind == PAINT_IMAGE || kind == PAINT_NEAREST) {
        return imageColor(vec2f(p, q), rel, flagsOf(), kind == PAINT_NEAREST);
    }
    if (kind == 2u) {
        return rampColor(spreadT(sqrt(p * p + q * q), spread));
    }
    if (kind == 3u) {
        let t = atan2(p, -q) * 0.15915494309189535 - instances[it].paint0.w;
        return rampColor(t - floor(t));
    }
    let f = focalT(p, q);
    if (!f.ok) {
        return vec4f();
    }
    return rampColor(spreadT(f.t, spread));
}

// ---------------------------------------------------------------------------
// Layers (raster/blend.go)
// ---------------------------------------------------------------------------

const BLEND_MULTIPLY = 1u;
const BLEND_SCREEN = 2u;
const BLEND_OVERLAY = 3u;
const BLEND_DARKEN = 4u;
const BLEND_LIGHTEN = 5u;
const BLEND_COLOR_DODGE = 6u;
const BLEND_COLOR_BURN = 7u;
const BLEND_HARD_LIGHT = 8u;
const BLEND_SOFT_LIGHT = 9u;
const BLEND_DIFFERENCE = 10u;
const BLEND_EXCLUSION = 11u;
const BLEND_HUE = 12u;
const BLEND_SATURATION = 13u;
const BLEND_COLOR = 14u;
const BLEND_LUMINOSITY = 15u;
const BLEND_PLUS_LIGHTER = 16u;
const BLEND_SRC_IN = 17u;
const BLEND_SRC_OUT = 18u;
const BLEND_SRC_ATOP = 19u;
const BLEND_DST_OVER = 20u;
const BLEND_DST_IN = 21u;
const BLEND_DST_OUT = 22u;
const BLEND_DST_ATOP = 23u;
const BLEND_COPY = 24u;
const BLEND_XOR = 25u;

const FA_ALPHA = (1u << BLEND_SRC_IN) | (1u << BLEND_SRC_ATOP);
const FA_REST = (1u << BLEND_SRC_OUT) | (1u << BLEND_DST_OVER) | (1u << BLEND_DST_ATOP) | (1u << BLEND_XOR);
const FA_ONE = 1u << BLEND_COPY;
const FB_ALPHA = (1u << BLEND_DST_IN) | (1u << BLEND_DST_ATOP);
const FB_REST = (1u << BLEND_SRC_ATOP) | (1u << BLEND_DST_OUT) | (1u << BLEND_XOR);
const FB_ONE = 1u << BLEND_DST_OVER;
const UNBOUNDED = (1u << BLEND_SRC_IN) | (1u << BLEND_SRC_OUT) | (1u << BLEND_DST_IN) | (1u << BLEND_DST_ATOP) | (1u << BLEND_COPY);

fn porterDuff(mode: u32, s: vec4i, d: vec4i) -> vec4i {
    let m = 1u << mode;
    let fa = select(select(select(0, 255, (m & FA_ONE) != 0u), 255 - d.a, (m & FA_REST) != 0u), d.a, (m & FA_ALPHA) != 0u);
    let fb = select(select(select(0, 255, (m & FB_ONE) != 0u), 255 - s.a, (m & FB_REST) != 0u), s.a, (m & FB_ALPHA) != 0u);
    return (s * fa + d * fb + 127) / 255;
}

fn imul8(a: i32, b: i32) -> i32 {
    let t = a * b + 128;
    return (t + (t >> 8u)) >> 8u;
}

fn rdiv255(v: i32) -> i32 {
    return (v + 127) / 255;
}

fn chan8(v: i32, a: i32) -> i32 {
    return min(rdiv255(max(v, 0)), a);
}

fn hardLight(s: i32, sa: i32, d: i32, da: i32) -> i32 {
    return select(sa * da - 2 * (da - d) * (sa - s), 2 * s * d, 2 * s <= sa);
}

fn lum(c: vec3f) -> f32 {
    return 0.3 * c.r + 0.59 * c.g + 0.11 * c.b;
}

fn setLum(c0: vec3f, l0: f32) -> vec3f {
    var c = c0 + (l0 - lum(c0));
    let l = lum(c);
    let n = min(c.r, min(c.g, c.b));
    let x = max(c.r, max(c.g, c.b));
    if (n < 0.0 && l - n != 0.0) {
        c = l + (c - l) * l / (l - n);
    }
    if (x > 1.0 && x - l != 0.0) {
        c = l + (c - l) * (1.0 - l) / (x - l);
    }
    return c;
}

fn sat(c: vec3f) -> f32 {
    return max(c.r, max(c.g, c.b)) - min(c.r, min(c.g, c.b));
}

fn setSat(c: vec3f, s: f32) -> vec3f {
    let mn = min(c.r, min(c.g, c.b));
    let mx = max(c.r, max(c.g, c.b));
    if (mx > mn) {
        return (c - mn) * s / (mx - mn);
    }
    return vec3f();
}

fn blendPixel(mode: u32, src: vec4i, dst: vec4i) -> vec4i {
    // Variables: their channels are read by an index.
    var s = src;
    var d = dst;
    if (mode > BLEND_PLUS_LIGHTER) {
        return porterDuff(mode, s, d);
    }
    if (mode == BLEND_PLUS_LIGHTER) {
        return min(s + d, vec4i(255));
    }
    if (s.a == 0) {
        return d;
    }
    if (d.a == 0) {
        return s;
    }
    let sa = s.a;
    let da = d.a;
    let a = rdiv255(255 * (sa + da) - sa * da);
    var o = vec4i(0, 0, 0, a);
    let exact = mode <= BLEND_LIGHTEN || mode == BLEND_HARD_LIGHT || mode == BLEND_DIFFERENCE || mode == BLEND_EXCLUSION;
    if (exact) {
        for (var c = 0; c < 3; c++) {
            let sc = s[c];
            let dc = d[c];
            var v: i32;
            if (mode == BLEND_MULTIPLY) {
                v = sc * (255 - da) + dc * (255 - sa) + sc * dc;
            } else if (mode == BLEND_SCREEN) {
                v = 255 * (sc + dc) - sc * dc;
            } else if (mode == BLEND_OVERLAY) {
                v = sc * (255 - da) + dc * (255 - sa) + hardLight(dc, da, sc, sa);
            } else if (mode == BLEND_HARD_LIGHT) {
                v = sc * (255 - da) + dc * (255 - sa) + hardLight(sc, sa, dc, da);
            } else if (mode == BLEND_DARKEN) {
                v = 255 * (sc + dc) - max(sc * da, dc * sa);
            } else if (mode == BLEND_LIGHTEN) {
                v = 255 * (sc + dc) - min(sc * da, dc * sa);
            } else if (mode == BLEND_DIFFERENCE) {
                v = 255 * (sc + dc) - 2 * min(sc * da, dc * sa);
            } else {
                v = 255 * (sc + dc) - 2 * sc * dc;
            }
            o[c] = chan8(v, a);
        }
        return o;
    }
    let fsa = f32(sa) / 255.0;
    let fda = f32(da) / 255.0;
    let ps = vec3f(s.rgb) / 255.0;
    let pd = vec3f(d.rgb) / 255.0;
    var cs = vec3f(1.0);
    var cb = vec3f(1.0);
    for (var c = 0; c < 3; c++) {
        if (s[c] < sa) {
            cs[c] = f32(s[c]) / f32(sa);
        }
        if (d[c] < da) {
            cb[c] = f32(d[c]) / f32(da);
        }
    }
    var bl = vec3f();
    if (mode == BLEND_COLOR_DODGE) {
        for (var c = 0; c < 3; c++) {
            if (cb[c] == 0.0) {
                bl[c] = 0.0;
            } else if (cs[c] >= 1.0) {
                bl[c] = 1.0;
            } else {
                bl[c] = min(1.0, cb[c] / (1.0 - cs[c]));
            }
        }
    } else if (mode == BLEND_COLOR_BURN) {
        for (var c = 0; c < 3; c++) {
            if (cb[c] >= 1.0) {
                bl[c] = 1.0;
            } else if (cs[c] <= 0.0) {
                bl[c] = 0.0;
            } else {
                bl[c] = 1.0 - min(1.0, (1.0 - cb[c]) / cs[c]);
            }
        }
    } else if (mode == BLEND_SOFT_LIGHT) {
        for (var c = 0; c < 3; c++) {
            let b = cb[c];
            let f = cs[c];
            if (f <= 0.5) {
                bl[c] = b - (1.0 - 2.0 * f) * b * (1.0 - b);
            } else {
                let dd = select(sqrt(b), ((16.0 * b - 12.0) * b + 4.0) * b, b <= 0.25);
                bl[c] = b + (2.0 * f - 1.0) * (dd - b);
            }
        }
    } else if (mode == BLEND_HUE) {
        bl = setLum(setSat(cs, sat(cb)), lum(cb));
    } else if (mode == BLEND_SATURATION) {
        bl = setLum(setSat(cb, sat(cs)), lum(cb));
    } else if (mode == BLEND_COLOR) {
        bl = setLum(cs, lum(cb));
    } else {
        bl = setLum(cb, lum(cs));
    }
    let v = ps * (1.0 - fda) + pd * (1.0 - fsa) + fsa * fda * bl;
    return vec4i(min(vec3i(floor(clamp(v, vec3f(), vec3f(1.0)) * 255.0 + 0.5)), vec3i(a)), a);
}

// ---------------------------------------------------------------------------

@fragment
fn main(@builtin(position) position: vec4f, @location(0) @interpolate(flat) index: u32) -> @location(0) vec4f {
    it = index;
    let flags = flagsOf();
    let center = position.xy + tgt.origin;
    let rel = center - instances[it].origin.xy;
    let px = vec2i(floor(center));

    let kind = flags & KIND_MASK;
    var cov: f32;
    if ((flags & FULL) != 0u) {
        cov = 255.0;
    } else if (kind == KIND_ATLAS) {
        if ((flags & SHAPE_LOCAL) != 0u) {
            if (any(center < instances[it].bounds.xy) || any(center > instances[it].bounds.zw)) {
                discard;
                return vec4f();
            }
            cov = edgeCover(instances[it].tex.x, instances[it].tex.y, rel - 0.5);
        } else {
            cov = floor(textureLoad(coverage, px + instances[it].tex.xy, i32(instances[it].origin.z), 0).r * 255.0 + 0.5);
        }
    } else {
        cov = cover8(instances[it].shape, (flags & SHAPE_LOCAL) != 0u, rel);
        if (kind != 0u) {
            let box = select(255.0 - cov, cov, kind == KIND_INSET);
            if (box == 0.0) {
                discard;
                return vec4f();
            }
            let mode = (flags >> BLUR_SHIFT) & 3u;
            var v = 0.0;
            if (mode == 0u) {
                let w = instances[it].sigma.zw;
                let inv = instances[it].blur.inv;
                let invT = instances[it].blur.invT;
                let p = vec2f(inv.x * rel.x + inv.z * rel.y + invT.x,
                              inv.y * rel.x + inv.w * rel.y + invT.y) - 0.5 * w;
                if ((flags & SHADOW_TABLE) != 0u) {
                    v = softShadow(instances[it].blur, instances[it].sigma.xy, w, p);
                } else {
                    v = blurred(instances[it].blur, instances[it].sigma.xy, w, p);
                }
                v = clamp(v, 0.0, 1.0);
            } else if (mode != 3u) {
                v = cover8(instances[it].blur, mode == 2u, rel) / 255.0;
            }
            cov = floor(select(v, 1.0 - v, kind == KIND_INSET) * box + 0.5);
        }
    }
    if (((flags >> PAINT_SHIFT) & 7u) == PAINT_SPRITE) {
        cov = mul8(cov, f32(instances[it].head.z >> 24u));
    }

    let clip = (flags >> CLIP_SHIFT) & 3u;
    if (clip != 0u) {
        cov = mul8(cov, cover8(instances[it].clip, clip == 2u, rel));
    }
    if ((flags & CLIP_MASK) != 0u) {
        cov = mul8(cov, floor(textureLoad(coverage, px + instances[it].tex.zw, i32(instances[it].origin.w), 0).r * 255.0 + 0.5));
    }
    if ((flags & (LAYER | OPACITY)) == OPACITY) {
        cov = mul8(cov, f32(instances[it].head.y & 255u));
    }
    if (cov == 0.0) {
        discard;
        return vec4f();
    }
    if ((flags & LAYER) == 0u) {
        return paintColor(rel, px) * (cov / 255.0);
    }

    let lp = instances[it].head.y;
    let op = i32(lp & 255u);
    let mode = (lp >> 8u) & 255u;
    let maskKind = (lp >> 16u) & 255u;
    var s = vec4i();
    if (op != 0) {
        s = vec4i(textureLoad(image, px + instances[it].tex.xy, 0) * 255.0 + 0.5);
    }
    var k = op;
    if (maskKind != 0u) {
        let m = vec4u(textureLoad(layerMask, px + vec2i(instances[it].paint1.xy), 0) * 255.0 + 0.5);
        let mc = select(m.a, (13933u * m.r + 46871u * m.g + 4732u * m.b + 32768u) >> 16u, maskKind == 2u);
        k = imul8(k, i32(mc));
    }
    var c = i32(cov);
    if (mode == 0u) {
        if ((lp >> 24u) != 0u) {
            s = vec4i(imul8(s.r, k), imul8(s.g, k), imul8(s.b, k), imul8(s.a, k));
        } else {
            c = imul8(k, c);
        }
        if (c == 0 || s.a == 0) {
            discard;
            return vec4f();
        }
        return vec4f(s) * (f32(c) / 65025.0);
    }
    if (k != 255) {
        s = vec4i(imul8(s.r, k), imul8(s.g, k), imul8(s.b, k), imul8(s.a, k));
    }
    if (all(s == vec4i()) && ((1u << mode) & UNBOUNDED) == 0u) {
        discard;
        return vec4f();
    }
    let d = vec4i(textureLoad(backdrop, px + vec2i(instances[it].paint1.zw), 0) * 255.0 + 0.5);
    let r = blendPixel(mode, s, d);
    return vec4f((r * c + d * (255 - c) + 127) / 255) / 255.0;
}
