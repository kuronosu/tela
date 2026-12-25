# AAC test files

A chirp on each channel, 0.7 s in stereo at 44.1 kHz, encoded and decoded by
ffmpeg 9.1:

```bash
ffmpeg -f lavfi -i "aevalsrc='0.5*sin(2*PI*(200*t+700*t*t))|0.25*sin(2*PI*(3000*t-900*t*t))':s=44100:d=0.7" -c:a aac -b:a 96k chirp.m4a
ffmpeg -i chirp.m4a -c copy chirp.aac
ffmpeg -i chirp.m4a -c:a flac -sample_fmt s16 -compression_level 12 chirp.flac
ffmpeg -i ../../../../video/testdata/h264.mp4 -i chirp.m4a -map 0:v -map 1:a -c copy h264-aac.mp4
```

`chirp.flac` is the reference: ffmpeg's decoding of `chirp.m4a`, without the
1024 frames of delay that its edit list drops. ffmpeg's decoding of `chirp.aac`
is the same after those 1024, which nothing in that file tells of.

The others are for the systems' decoders (`aactest`): mono, 5.1 with a tone for each
channel, and HE-AAC, whose track says 22.05 kHz and whose sound is of 44.1. Without
PNS, the noise of a decoder's own.

```bash
o="-c:a aac -aac_pns 0 -fflags +bitexact"
ffmpeg -f lavfi -i "aevalsrc='0.5*sin(2*PI*(200*t+700*t*t))':s=48000:d=0.4" $o -b:a 48k mono.m4a
ffmpeg -f lavfi -i "aevalsrc='0.4*sin(2*PI*200*t)|0.4*sin(2*PI*300*t)|0.4*sin(2*PI*400*t)|0.4*sin(2*PI*50*t)|0.4*sin(2*PI*500*t)|0.4*sin(2*PI*600*t)':s=48000:d=0.3:c=5.1" $o -b:a 192k surround.m4a
ffmpeg -f lavfi -i "aevalsrc='0.5*sin(2*PI*(200*t+700*t*t))|0.25*sin(2*PI*(3000*t-900*t*t))':s=22050:d=0.4" $o -b:a 48k lc.aac
python3 sbr.py lc.aac he.aac && ffmpeg -i he.aac -c copy -fflags +bitexact he.m4a
for n in mono surround he; do ffmpeg -i $n.m4a -c:a flac -sample_fmt s16 -compression_level 12 -fflags +bitexact $n.flac; done
```
