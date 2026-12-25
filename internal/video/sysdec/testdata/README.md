# Clips of the systems' decoders

What `sysdectest` decodes with the decoder of each system, against the MD5 of ffmpeg's
planes (in `sysdectest.Clips`). 130x74 is no multiple of 16. Made with ffmpeg 9.1:

```bash
src="-f lavfi -i testsrc2=size=130x74:rate=10 -frames:v 24"
o="-fflags +bitexact -flags +bitexact -pix_fmt yuv420p"
ffmpeg $src $o -c:v libx264 -profile:v baseline -crf 34 -g 8 -color_range pc -colorspace smpte170m \
	-vf scale=out_range=pc:out_color_matrix=smpte170m h264-baseline.mp4
ffmpeg $src $o -c:v libx264 -profile:v high -crf 34 -g 8 -bf 3 -refs 4 -x264-params b-pyramid=normal:open-gop=1 h264-high.mp4
ffmpeg -i h264-high.mp4 -c copy -bsf:v h264_metadata=crop_left=6:crop_top=4 h264-corner.mp4
# To be turned, by the file and by a message in the stream, for which its md5 wants -noautorotate.
ffmpeg -display_rotation 90 -i h264-baseline.mp4 -frames:v 8 -c copy -fflags +bitexact \
	-bsf:v h264_metadata=display_orientation=insert:rotate=90 h264-turned.mp4
ffmpeg -f lavfi -i testsrc2=size=130x76:rate=10 -frames:v 16 -fflags +bitexact -pix_fmt yuv420p -c:v libx264 \
	-crf 36 -g 8 -flags +ildct+ilme+bitexact h264-interlaced.mp4
ffmpeg $src $o -c:v libx265 -crf 34 -g 8 -tag:v hvc1 -colorspace bt709 \
	-x265-params log-level=none:info=0:bframes=3:open-gop=1:keyint=8:min-keyint=8 h265-main.mp4
ffmpeg -i h265-main.mp4 -c copy -bsf:v hevc_metadata=crop_left=6:crop_top=4 -tag:v hvc1 h265-corner.mp4
ffmpeg $src $o -pix_fmt yuv420p10le -c:v libx265 -crf 34 -g 8 -tag:v hvc1 \
	-x265-params log-level=none:info=0:keyint=8:min-keyint=8 h265-main10.mp4

# The size changes at the packet 8, with the parameters in the packets.
ffmpeg -t 0.8 -i h264-baseline.mp4 -c copy -bsf:v h264_mp4toannexb a.h264
ffmpeg -f lavfi -i testsrc2=size=98x66:rate=10 -frames:v 8 $o -c:v libx264 -profile:v high -bf 0 -crf 34 -g 8 b.h264
cat a.h264 b.h264 > ab.h264
ffmpeg -r 10 -f h264 -i ab.h264 -c copy h264-sizes.mp4

ffmpeg -flags unaligned -i CLIP -fps_mode passthrough -f rawvideo -pix_fmt yuv420p - | md5sum # yuv420p10le for main10
```

`h264-unsaid.mp4` is `h264-high.mp4` with an SPS without its VUI, which says how many
pictures wait for another: the bytes that it had are zeros after the SPS.

Those of VP8, VP9 and AV1 are of 131x75, an odd size. Their MD5 is also that of Tela's
decoders (`TestClips` of `video/codecs`).

```bash
src="-f lavfi -i testsrc2=size=132x76:rate=10 -frames:v 24 -vf crop=131:75:0:0:exact=1"
o="-fflags +bitexact -flags +bitexact -threads 1 -pix_fmt yuv420p"
# With frames that are not shown: packets of VP8, and in superframes of VP9.
for p in 1 2; do ffmpeg -y $src $o -c:v libvpx -crf 40 -b:v 60k -g 12 -auto-alt-ref 1 -lag-in-frames 16 -pass $p vp8.webm; done
for p in 1 2; do ffmpeg -y $src $o -c:v libvpx-vp9 -crf 50 -b:v 0 -g 12 -auto-alt-ref 1 -lag-in-frames 16 -pass $p \
	-colorspace bt709 -color_range pc vp9.webm; done
ffmpeg $src $o -pix_fmt yuv420p10le -c:v libvpx-vp9 -profile:v 2 -crf 50 -b:v 0 -g 8 vp9-10bit.mp4
# Its sequence header is only in the av1C. ffmpeg does not play it: the md5 is that of a.mp4.
ffmpeg $src $o -c:v libaom-av1 -crf 50 -b:v 0 -g 8 -cpu-used 6 -lag-in-frames 8 -colorspace bt709 a.mp4
ffmpeg -i a.mp4 -c copy -fflags +bitexact -bsf:v filter_units=remove_types=1 av1.mp4
# With frames that are shown by a later packet of 3 bytes.
ffmpeg $src $o -pix_fmt yuv420p10le -c:v libaom-av1 -crf 50 -b:v 0 -g 8 -cpu-used 6 av1-10bit.webm

# The size changes at the packet 8, a key frame.
sizes() {
	ffmpeg $src $o -frames:v 8 -g 8 "${@:2}" a.webm
	ffmpeg -f lavfi -i testsrc2=size=98x66:rate=10 -frames:v 8 $o -g 8 "${@:2}" b.webm
	printf "file a.webm\nfile b.webm\n" > ab.txt
	ffmpeg -f concat -i ab.txt -c copy -fflags +bitexact $1-sizes.webm
}
sizes vp8 -c:v libvpx -b:v 60k -crf 40
sizes vp9 -c:v libvpx-vp9 -crf 50 -b:v 0
sizes av1 -c:v libaom-av1 -crf 50 -b:v 0 -cpu-used 6

ffmpeg -i CLIP -fps_mode passthrough -noautoscale -f rawvideo -pix_fmt yuv420p - | md5sum # yuv420p10le for 10bit
```
