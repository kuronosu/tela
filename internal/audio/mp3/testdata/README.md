# Fixtures of the MP3 decoder

Synthetic sound: a chirp with bursts of noise on the left, which make LAME use
short blocks, a sine and pieces of another chirp on the right. Made with LAME
4.0 and FFmpeg 9.1; the noise of `random(0)` is the same in every run.

`src RATE CHANNELS SECONDS` is:

```bash
ffmpeg -f lavfi -i "aevalsrc='0.35*sin(2*PI*(300+900*t)*t)+0.5*(random(0)-0.5)*exp(-60*mod(t,0.23))|0.35*sin(2*PI*440*t)+0.3*sin(2*PI*(1500+800*t)*t)*gt(mod(t,0.2),0.15)':s=RATE:d=SECONDS" -ac CHANNELS -c:a pcm_s16le src.wav
```

| File | Commands |
|---|---|
| `vbr-44100-stereo.mp3` | `src 44100 2 1.2`; `lame -V5 -m j --tt Chirps --ta "Tela tests" --tl Fixtures --tn 3/12 --add-id3v2 src.wav` |
| `cbr-44100-crc.mp3` | `src 44100 2 0.7`; `lame --resample 44.1 -b 96 -p -m j src.wav` |
| `noinfo-44100.mp3` | the same source; `lame --resample 44.1 -t -b 80 -m s src.wav` |
| `free-44100.mp3` | the same source; `lame --freeformat -b 150 src.wav` |
| `cbr-48000-mono.mp3` | `src 48000 1 0.7`; `lame --resample 48 -b 64 src.wav` |
| `cbr-32000-stereo.mp3` | `src 32000 2 0.7`; `lame --resample 32 -b 64 -m j src.wav` |
| `cbr-24000-joint.mp3` | `src 24000 2 0.7`; `lame -b 64 -m f src.wav` |
| `vbr-22050-mono.mp3` | `src 22050 1 0.7`; `lame -V5 --resample 22.05 src.wav` |
| `vbr-48000-lavc.mp3` | `src 48000 2 0.5`; `ffmpeg -i src.wav -c:a libmp3lame -q:a 6` |
| `vbr-16000-stereo.mp3` | `src 16000 2 0.7`; `lame -V6 src.wav` |
| `cbr-12000-stereo.mp3` | `src 12000 2 0.7`; `lame --resample 12 -b 40 src.wav` |
| `cbr-11025-mono.mp3` | `src 11025 1 0.7`; `lame --resample 11.025 -b 40 src.wav` |
| `cbr-8000-mono.mp3` | `src 8000 1 0.7`; `lame --resample 8 -b 32 src.wav` |
| `layer2-44100-stereo.mp2` | `src 44100 2 0.4`; `ffmpeg -i src.wav -c:a mp2 -b:a 160k -f mp2` |
| `layer2-32000-mono.mp2` | `src 32000 1 0.4`; `ffmpeg -i src.wav -c:a mp2 -b:a 48k -f mp2` |
| `layer2-24000-stereo.mp2` | `src 24000 2 0.4`; `ffmpeg -i src.wav -c:a mp2 -b:a 64k -f mp2` |
| `noinfo-44100-mono.mp3` | `aevalsrc='0.35*sin(2*PI*440*t)':s=44100:d=0.4` in mono; `lame --resample 44.1 -t -b 48 src.wav` |

No encoder at hand writes Layer I or intensity stereo: `layer1Stream` and
`withIntensity` of `mp3_test.go` make `layer1-48000-joint`, `intensity-44100`
and `intensity-24000`.

## References

`NAME.ref` has one in 61 of the samples (of all channels, interleaved) that
another decoder gives for `NAME`, as little endian float32, over its whole
length: 61 is prime, so every frame and channel has some. The decoder is
FFmpeg's, `ffmpeg -c:a DEC -i FILE -f f32le`, with `mp3float`, `mp2float` or
`mp1float` (its default for Layer II rounds to 16 bits), but for
`free-44100`, which FFmpeg does not read: `mpg123 -e f32`. Then:

```bash
python3 -c "import sys,array; a=array.array('f',sys.stdin.buffer.read()); sys.stdout.buffer.write(a[::61].tobytes())"
```

`go test -v -run TestFixtures` prints the difference with each. When they were
made, it was at most 2.1e-6, with an RMS of 1.9e-7 (-134 dB of full scale), over
all of them.
