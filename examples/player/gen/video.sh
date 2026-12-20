#!/bin/sh
# Makes examples/player/clips/golden-hour.webm, the video that the player plays
# beside its music: 640x360, 24 frames a second, 12 seconds, VP9 and Opus, about
# 130 KB. It is original and the project's own (the project's license), made
# with ffmpeg from synthetic sources only (lavfi): slow gradients and twelve
# bars that rise and fall by sine waves, over twelve seconds of Golden Hour,
# one of the example's pieces (see gen/main.go), cut at 8 s, faded and encoded
# again in Opus. No third-party footage.
#
#	sh examples/player/gen/video.sh
#
# It needs ffmpeg with libvpx-vp9 and libopus, and examples/player/music (go run
# ./examples/player/gen -o examples/player/music makes it).
set -eu
cd "$(dirname "$0")/.."

BARS=""
for k in 0 1 2 3 4 5 6 7 8 9 10 11; do
	x=$((64 + k * 44))
	h="30+120*abs(sin(t*(1.3+0.37*$k)+$k*0.9))"
	BARS="$BARS,drawbox=x=$x:y='ih*0.72-($h)':w=28:h='$h':color=white@0.85:t=fill:replace=0"
done

ffmpeg -v error -y \
	-f lavfi -i "gradients=s=640x360:r=24:d=12:speed=0.012:n=3:c0=0x2e1065:c1=0x7c3aed:c2=0xdb2777:seed=11,format=yuv420p$BARS" \
	-ss 8 -t 12 -i music/golden-hour.ogg \
	-map 0:v -map 1:a -af "afade=t=in:d=0.4,afade=t=out:st=11.4:d=0.6" \
	-c:v libvpx-vp9 -crf 40 -b:v 0 -g 72 -row-mt 1 -cpu-used 1 \
	-c:a libopus -b:a 40k -t 12 -map_metadata -1 -fflags +bitexact \
	clips/golden-hour.webm
