# Test fixtures of package flac

Small files made with flac 1.5.0 and ffmpeg n9.1 from a synthetic signal
(tones with a tremolo and a little noise), so the tests need neither tool.
`ffmpeg.sha256` holds, for each file, the SHA-256 of the samples that ffmpeg
decodes from it (`ffmpeg -i FILE -f f32le -`), the format and the number of
frames; the tests compare the hash of what the decoder returns with it, and
check the MD5 of STREAMINFO of each (`flac -t` accepts all of them).

The sources, made once, with `N` the number of channels and `EXPR N` the
expressions of the channels joined by `|`. Channel `C` (from 0) is a tone of
`F = 196*(C+1)` Hz with a tremolo, a second tone and noise, with `G = 1500+410*C`
and `M = 2+C` written out as numbers:

```
0.42*sin(2*PI*F*t)*(0.65+0.35*sin(2*PI*M*t))+0.18*sin(2*PI*G*t)*sin(2*PI*(M+1)*t)+0.004*(random(C)-0.5)
```

and then

```
ffmpeg -f lavfi -i "aevalsrc='EXPR N':s=44100:d=0.5" -c:a pcm_s32le mN.wav
```

and, for the bit depths that ffmpeg does not write, a WAVE_FORMAT_EXTENSIBLE
file with valid bits that `flac` reads, made by `mkwav.py VALID [VALUE]` from
`ffmpeg -i mN.wav -f s32le mN.s32` on its standard input (the samples of
VALUE bits, left-justified in VALID bits, in whole bytes):

```
import sys, struct, array
valid = int(sys.argv[1])
value = int(sys.argv[2]) if len(sys.argv) > 2 else valid
cont = (valid + 7) // 8
a = array.array("i")
a.frombytes(sys.stdin.buffer.read())
data = b"".join((((x >> (32 - value)) << (valid - value)) << (8 * cont - valid)).to_bytes(cont, "little", signed=True) for x in a)
ch, rate = 2, 44100
fmt = struct.pack("<HHIIHHHHI", 0xFFFE, ch, rate, rate * ch * cont, ch * cont, cont * 8, 22, valid, 3)
fmt += struct.pack("<H", 1) + bytes.fromhex("000000001000800000aa00389b71")
body = b"WAVE" + b"fmt " + struct.pack("<I", len(fmt)) + fmt + b"data" + struct.pack("<I", len(data)) + data
sys.stdout.buffer.write(b"RIFF" + struct.pack("<I", len(body)) + body)
```

The fixtures:

- `ffmpeg -f lavfi -i "color=c=0xc08040:s=24x24:d=1,drawbox=x=4:y=4:w=10:h=10:color=white:t=fill" -frames:v 1 cover.png`
- `ffmpeg -i m2.wav -af atrim=end_sample=7000 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -b 1152 -S 8x -P 300 -T TITLE=Tela etude -T ARTIST=The Tones -T ALBUM=Synthetic -T TRACKNUMBER=3 --picture=3|image/png|front|24x24x24|cover.png -o s16_stereo_seek.flac x.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=4000 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -5 -V -o s16_stereo_5.flac x.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=2000 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -0 -V -o s16_stereo_0.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=3000 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -b 576 -o s16_mono_b576.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=2000 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -b 250 -o s16_mono_b250.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=2500 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -b 1000 -o s16_mono_b1000.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1500 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -3 -V -b 192 -o s16_mono_b192.flac x.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=2500 -c:a pcm_s24le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -o s24_stereo.flac x.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=1500 -c:a pcm_s32le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -o s32_stereo.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=3000 -c:a pcm_u8 x.wav (with -fflags +bitexact); flac --no-padding -8 -V -o s8_mono.flac x.wav`
- `ffmpeg -i m3.wav -af atrim=end_sample=1500 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -o s16_3ch.flac x.wav`
- `ffmpeg -i m6.wav -af atrim=end_sample=600 -c:a pcm_s24le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -o s24_51.flac x.wav`
- `ffmpeg -i m8.wav -af atrim=end_sample=800 -c:a pcm_s16le x.wav (with -fflags +bitexact); flac --no-padding -8 -V -o s16_71.flac x.wav`
- `head -c 24000 m2.s32 | python3 -I mkwav.py 24 16 > x.wav; flac --no-padding -8 -V -o s24_wasted8.flac x.wav`
- `head -c 24000 m2.s32 | python3 -I mkwav.py 4 > x.wav; flac --no-padding --lax -8 -V -o s4_stereo.flac x.wav`
- `head -c 24000 m2.s32 | python3 -I mkwav.py 12 > x.wav; flac --no-padding --lax -8 -V -o s12_stereo.flac x.wav`
- `head -c 24000 m2.s32 | python3 -I mkwav.py 20 > x.wav; flac --no-padding --lax -8 -V -o s20_stereo.flac x.wav`
- `ffmpeg -i m2.wav -af atrim=end_sample=2000 -c:a flac -sample_fmt s16 -ch_mode indep -frame_size 1000 ff_indep.flac`
- `ffmpeg -i m2.wav -af atrim=end_sample=2000 -c:a flac -sample_fmt s16 -ch_mode left_side -frame_size 1000 ff_left_side.flac; metaflac --remove --block-type=PADDING --dont-use-padding ff_left_side.flac`
- `ffmpeg -i m2.wav -af atrim=end_sample=2000 -c:a flac -sample_fmt s16 -ch_mode right_side -frame_size 1000 ff_right_side.flac; metaflac --remove --block-type=PADDING --dont-use-padding ff_right_side.flac`
- `ffmpeg -i m2.wav -af atrim=end_sample=2000 -c:a flac -sample_fmt s16 -ch_mode mid_side -frame_size 1000 ff_mid_side.flac; metaflac --remove --block-type=PADDING --dont-use-padding ff_mid_side.flac`
- `ffmpeg -i m2.wav -af atrim=end_sample=2000 -c:a flac -sample_fmt s32 -compression_level 12 ff_s24_lpc12.flac; metaflac --remove --block-type=PADDING --dont-use-padding ff_s24_lpc12.flac`
- `ffmpeg -f lavfi -i anoisesrc=d=0.03:c=white:a=1.0:r=44100:seed=1 -c:a pcm_s16le x.wav; flac --no-padding -8 -V -o noise16.flac x.wav`
- `ffmpeg -f lavfi -i anullsrc=r=44100:cl=stereo -t 0.05 -c:a pcm_s16le x.wav; flac --no-padding -8 -V -o silence16.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1500 -ar 8000 -c:a pcm_s16le x.wav; flac --no-padding -8 -V -o rate8000.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1500 -ar 12000 -c:a pcm_s16le x.wav; flac --no-padding -8 -V -o rate12000.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1500 -ar 11025 -c:a pcm_s16le x.wav; flac --no-padding -8 -V -o rate11025.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1500 -ar 96000 -c:a pcm_s16le x.wav; flac --no-padding -8 -V -o rate96000.flac x.wav`
- `ffmpeg -i m1.wav -af atrim=end_sample=1500 -ar 192000 -c:a pcm_s16le x.wav; flac --no-padding -8 -V -o rate192000.flac x.wav`

`ffmpeg.sha256` is made with, for each file:

```
echo "FILE $(ffmpeg -v error -i FILE -f f32le - | sha256sum | cut -d' ' -f1) RATE CHANNELS FRAMES"
```

The encoder of the package is compared with `flac -5` on the frames of some of
these files, decoded to WAV (`flac -d`) and encoded again with
`flac --no-padding --no-seektable -5` (the bytes after the metadata blocks;
the table is in `encode_test.go`).

`flac -t FILE` accepts every file. Other cases (frames of variable size,
damaged frames, an ID3v2 tag in front, Rice escape codes, hostile headers) are
built by the tests from these files and from their own encoder.
