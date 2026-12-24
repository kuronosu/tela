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
