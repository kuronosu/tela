# Fixtures of the Opus decoder

Made with ffmpeg 9.1 (libopus) by the commands below, run from this directory,
and used by `internal/audio/ogg/codecs_test.go`. `$ff`, the signals, `/tmp/tones6.wav`,
`/tmp/tones8.wav` and `$TAGS` are the ones of `../../vorbis/testdata/README.md`.

```bash
$ff -f lavfi -i "aevalsrc='$MUSIC':s=48000:d=2" -c:a pcm_f32le /tmp/music48.wav
$ff -f lavfi -i "aevalsrc='$VOICE':s=48000:d=2" -c:a pcm_f32le /tmp/voice48.wav
opus="-page_duration 250000 -c:a libopus"
$ff -i /tmp/music48.wav $opus -b:a 96k "${TAGS[@]}" music.opus                     # CELT
$ff -i /tmp/voice48.wav -ar 16000 $opus -b:a 12k -application voip -frame_duration 60 silk.opus
$ff -i /tmp/voice48.wav $opus -b:a 14k -application voip hybrid.opus
$ff -i /tmp/voice48.wav $opus -b:a 28k -application voip mixed.opus                # goes from one mode to another
$ff -i /tmp/tones6.wav $opus -b:a 192k -mapping_family 1 surround51.opus
$ff -i /tmp/tones8.wav $opus -b:a 256k -mapping_family 1 surround71.opus
$ff -i /tmp/tones8.wav -af 'pan=3c|c0=c0|c1=c1|c2=c2' $opus -b:a 96k -mapping_family 255 discrete3.opus

# The references: 2048 frames from the frame 16,384 on, of libopus, which
# ffmpeg gives in 16 bits. Its own Opus decoder resamples SILK in another way.
for f in music silk hybrid mixed; do
  $ff -c:a libopus -i $f.opus -af atrim=start_sample=16384:end_sample=18432 -f s16le $f.s16
done
```

The test vectors of RFC 8251 are not here: see `vectors_test.go`.
