// The WGSL of filter.frag, for WebGPU (webgpu_js.go). The two are kept
// equal function by function: a change in one is made in the other, and
// TestCompare runs on both. Read the comments there; the ones here only say
// what WGSL needs otherwise.

struct Instance {
    bounds: vec4f,
    head: vec4u,
    src: vec4i,
    srcRect: vec4i,
    axis: vec4i,
    aux: vec4i,
    auxRect: vec4i,
    color: vec4u,
    mirror: vec4i,
    post: vec4u,
    unused: array<vec4f, 14>,
}

struct Target {
    scale: vec2f,
    origin: vec2f,
}

@group(0) @binding(0) var<storage, read> instances: array<Instance>;
@group(0) @binding(5) var<storage, read> taps: array<vec2f>;
@group(0) @binding(7) var<uniform> tgt: Target;
@group(1) @binding(0) var source: texture_2d<f32>;
@group(1) @binding(1) var content: texture_2d<f32>;

const STEP_TAPS = 0u;
const STEP_UP = 1u;
const STEP_COPY = 2u;
const FLAG_ROUND = 1u;
const FLAG_DROP = 2u;
const FLAG_MIRROR = 4u;
const FLAG_MIRROR_AUX = 8u;

fn floorDiv(a: vec2i, b: vec2i) -> vec2i {
    const K = 1 << 23u;
    return (a + K) / b - K / b;
}

fn mirror(j: i32, n: i32) -> i32 {
    let period = 2 * n;
    let i = (j + period * ((1 << 22u) / period + 1)) % period;
    return select(period - 1 - i, i, i < n);
}

fn mirrored(q: vec2i, m: vec4i) -> vec2i {
    var d = q - m.xy;
    if (d.x < 0 || d.x >= m.z) {
        d.x = mirror(d.x, m.z);
    }
    if (d.y < 0 || d.y >= m.w) {
        d.y = mirror(d.y, m.w);
    }
    return m.xy + d;
}

var<private> srcRect: vec4i;
var<private> srcOffset: vec2i;
var<private> srcMirror: vec4i;
var<private> srcMirrored: bool;

fn texel(at: vec2i) -> vec4f {
    var q = at;
    if (q.x < srcRect.x || q.y < srcRect.y || q.x >= srcRect.z || q.y >= srcRect.w) {
        return vec4f();
    }
    if (srcMirrored) {
        q = mirrored(q, srcMirror);
    }
    return textureLoad(source, q + srcOffset, 0);
}

fn unit8(v: f32) -> f32 {
    return floor(clamp(v, 0.0, 1.0) * 255.0 + 0.5);
}

fn colorMatrix(s: vec4u, at: u32) -> vec4u {
    var c = vec4f();
    if (s.a > 0u) {
        c = vec4f(vec3f(s.rgb) / f32(s.a), f32(s.a) / 255.0);
    }
    var o: vec4f;
    for (var row = 0u; row < 4u; row++) {
        let i = row * 5u;
        let a = taps[at + (i >> 1u)];
        let b = taps[at + (i >> 1u) + 1u];
        let d = taps[at + (i >> 1u) + 2u];
        let even = (i & 1u) == 0u;
        let k = select(vec4f(a.y, b, d.x), vec4f(a, b), even);
        let last = select(d.y, d.x, even);
        o[row] = clamp(k.x * c.r + k.y * c.g + k.z * c.b + k.w * c.a + last, 0.0, 1.0);
    }
    return vec4u(vec4f(unit8(o.r * o.a), unit8(o.g * o.a), unit8(o.b * o.a), unit8(o.a)));
}

@fragment
fn main(@builtin(position) position: vec4f, @location(0) @interpolate(flat) it: u32) -> @location(0) vec4f {
    let step_ = instances[it].head.x;
    let flags = instances[it].head.y;
    let p = vec2i(floor(position.xy + tgt.origin));
    var v = vec4f();
    srcRect = instances[it].srcRect;
    srcOffset = instances[it].src.xy;
    srcMirror = instances[it].mirror;
    srcMirrored = (flags & FLAG_MIRROR) != 0u;

    if (step_ == STEP_TAPS) {
        var base = p * instances[it].src.zw;
        let first = instances[it].head.z;
        let n = instances[it].head.w;
        let ax = instances[it].axis.xy;
        // Without taps (n 0) the last one named here is not one: the index
        // is only read, and the loops run no times.
        let a = base + ax * i32(taps[first].x);
        let b = base + ax * i32(taps[first + max(n, 1u) - 1u].x);
        var r = srcRect;
        if (srcMirrored) {
            r = vec4i(max(r.xy, srcMirror.xy), min(r.zw, srcMirror.xy + srcMirror.zw));
        }
        if (n > 0u && a.x >= r.x && a.y >= r.y && b.x < r.z && b.y < r.w) {
            base += srcOffset;
            for (var k = 0u; k < n; k++) {
                let tw = taps[first + k];
                v += tw.y * textureLoad(source, base + ax * i32(tw.x), 0);
            }
        } else {
            for (var k = 0u; k < n; k++) {
                let tw = taps[first + k];
                v += tw.y * texel(base + ax * i32(tw.x));
            }
        }
    } else if (step_ == STEP_UP) {
        let f = instances[it].axis.xy;
        let t = 2 * (p - instances[it].axis.zw) + 1 - f;
        let i = floorDiv(t, 2 * f);
        let w1 = vec2f(t - 2 * f * i) / vec2f(2 * f);
        let w0 = 1.0 - w1;
        if (i.x >= srcRect.x && i.y >= srcRect.y && i.x + 1 < srcRect.z && i.y + 1 < srcRect.w) {
            let q = i + srcOffset;
            v = w0.y * (w0.x * textureLoad(source, q, 0) + w1.x * textureLoad(source, q + vec2i(1, 0), 0))
              + w1.y * (w0.x * textureLoad(source, q + vec2i(0, 1), 0) + w1.x * textureLoad(source, q + vec2i(1, 1), 0));
        } else {
            v = w0.y * (w0.x * texel(i) + w1.x * texel(i + vec2i(1, 0)))
              + w1.y * (w0.x * texel(i + vec2i(0, 1)) + w1.x * texel(i + vec2i(1, 1)));
        }
    } else {
        v = texel(p * instances[it].src.zw);
    }

    if ((flags & FLAG_DROP) != 0u) {
        var q = p;
        var c = vec4u();
        let aux = instances[it].auxRect;
        if (q.x >= aux.x && q.y >= aux.y && q.x < aux.z && q.y < aux.w) {
            if ((flags & FLAG_MIRROR_AUX) != 0u) {
                q = mirrored(q, instances[it].mirror);
            }
            c = vec4u(textureLoad(content, q + instances[it].aux.xy, 0) * 255.0 + 0.5);
        }
        let k = u32(unit8(v.a)) * (255u - c.a);
        v = vec4f((c * 65025u + instances[it].color * k + 32512u) / 65025u) / 255.0;
    } else if ((flags & FLAG_ROUND) != 0u) {
        v = floor(clamp(v, vec4f(), vec4f(1.0)) * 255.0 + 0.5) / 255.0;
    }
    for (var k = 0u; k < instances[it].post.y; k++) {
        v = vec4f(colorMatrix(vec4u(v * 255.0 + 0.5), instances[it].post.x + 10u * k)) / 255.0;
    }
    return v;
}
