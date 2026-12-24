#!/bin/sh
# Makes the Metal shaders (metal.go, ADR-384) from the SPIR-V ones, so that
# the statements are those of the GLSL sources:
#
#	sh internal/gfx/gpu/shaders/metal.sh
#
# after the SPIR-V changes (TestMetalShaders fails until then). It needs
# SPIRV-Cross, a development tool like glslangValidator: SPIRV_CROSS names it,
# and 1.4.363 made the files checked in. In what it writes, this changes:
#
#   - the bindings, which have no descriptor sets in Metal: the push constants
#     are the buffer 7 and the ramps the texture 5 (mslBuffer and mslTexture
#     constants);
#   - no samplers: every texel is read by its coordinates;
#   - fast::min, max and clamp, undefined for the infinities that arcCover
#     makes, are the precise ones;
#   - a discarded fragment goes on in Metal, so it returns.
#
# --flip-vert-y: clip space has y up in Metal and down in Vulkan.
set -eu
cd "$(dirname "$0")"
for s in quad.vert quad.frag plain.frag filter.frag; do
	{
		echo "// Made from $s.spv by metal.sh: do not edit."
		echo "// sha256 $(sha256sum "$s.spv" | cut -d' ' -f1)"
		echo
		"${SPIRV_CROSS:-spirv-cross}" "$s.spv" --msl --msl-ios --msl-version 20400 --msl-decoration-binding --flip-vert-y |
			sed -e 's/\(constant Target& target \[\[buffer(\)0/\17/' \
				-e 's/\(ramps \[\[texture(\)2/\15/' \
				-e 's/, sampler [A-Za-z]*Smplr\( \[\[sampler([0-9]*)\]\]\)*//g' \
				-e 's/, [A-Za-z]*Smplr\b//g' \
				-e 's/\bfast::/precise::/g' \
				-e 's/^\( *\)discard_fragment();/&\n\1return out;/'
	} >"$s.metal"
done
