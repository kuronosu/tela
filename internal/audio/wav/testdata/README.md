# Test fixtures of package wav

Small files made with ffmpeg (n9.1) from a synthetic signal (tones with a
tremolo and a little noise), so the tests need neither tool. `ffmpeg.sha256`
holds, for each file, the SHA-256 of the samples that ffmpeg decodes from it
(`ffmpeg -i FILE -f f32le -`) and the format; the tests compare the hash of
what the decoder returns with it.

The sources, made once, with `N` the number of channels and `EXPR N` the
expressions of the channels joined by `|`. Channel `C` (from 0) is a tone of
`F = 196*(C+1)` Hz with a tremolo, a second tone and noise, with `G = 1500+410*C`
and `M = 2+C` written out as numbers:

```
0.42*sin(2*PI*F*t)*(0.65+0.35*sin(2*PI*M*t))+0.18*sin(2*PI*G*t)*sin(2*PI*(M+1)*t)+0.004*(random(C)-0.5)
```

and then

```
ffmpeg -f lavfi -i "aevalsrc='EXPR N':s=44100:d=0.5" -c:a pcm_f32le mN.wav
```

Each fixture, from one of the sources, with the filter
`-af atrim=end_sample=FRAMES`:

- `ffmpeg -i m1.wav -af atrim=end_sample=1000 -c:a pcm_u8 u8_mono.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=1000 -c:a pcm_s16le s16_stereo.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=1000 -c:a pcm_s24le s24_stereo.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1001 -c:a pcm_s24le s24_mono_odd.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=800 -c:a pcm_s32le s32_stereo.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=800 -c:a pcm_f32le f32_stereo.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=600 -c:a pcm_f64le f64_mono.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1000 -c:a pcm_alaw alaw_mono.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1000 -c:a pcm_mulaw mulaw_mono.wav`
- `ffmpeg -i m6.wav -af atrim=end_sample=700 -c:a pcm_s16le s16_51.wav`
- `ffmpeg -i m6.wav -af atrim=end_sample=700 -c:a pcm_s16le -channel_layout 5.1(side) s16_51_side.wav`
- `ffmpeg -i m8.wav -af atrim=end_sample=400 -c:a pcm_s24le s24_71.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=600 -c:a pcm_s16le -metadata title=Tela etude -metadata artist=The Tones -metadata album=Synthetic -metadata track=3/9 s16_tags.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=600 -c:a pcm_s16le -rf64 always s16_rf64.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=600 -c:a pcm_s16le -write_bext 1 -metadata description=a bext chunk s16_bext.wav`

`ffmpeg.sha256` is made with, for each file:

```
echo "FILE $(ffmpeg -v error -i FILE -f f32le - | sha256sum | cut -d' ' -f1) RATE CHANNELS FRAMES"
```

Other cases (RF64 without the size in the data chunk, a data chunk before the
fmt chunk, sizes of 0 and 0xFFFFFFFF, truncation, hostile headers) are built
by the tests from these files.
