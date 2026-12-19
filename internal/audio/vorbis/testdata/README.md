# Fixtures of the Vorbis decoder

Made with ffmpeg 9.1 (libvorbis) by the commands below, run from this
directory, and used by `internal/audio/ogg/codecs_test.go`. The signals are
synthetic: a sweep with noise bursts, which makes long and short blocks; tones
with a tremolo; and a tone of its own for every channel of the surround files.
The serial numbers of the streams are random, and all that changes if they are
made again.

```bash
ff="ffmpeg -v error -y -bitexact"
MUSIC="0.25*sin(2*PI*(200+400*t)*t)+0.3*exp(-30*mod(t,0.31))*(2*random(0)-1)|0.2*sin(2*PI*440*t)*(0.5+0.5*sin(2*PI*3*t))+0.3*exp(-30*mod(t,0.31))*(2*random(1)-1)"
VOICE="(0.15*sin(2*PI*140*t)+0.12*sin(2*PI*280*t)+0.1*sin(2*PI*700*t)+0.06*sin(2*PI*1120*t)+0.05*sin(2*PI*2520*t))*(0.6+0.4*sin(2*PI*4*t))+0.01*(2*random(0)-1)"
TONES="0.2*sin(2*PI*400*t)|0.2*sin(2*PI*600*t)|0.2*sin(2*PI*800*t)|0.2*sin(2*PI*60*t)|0.2*sin(2*PI*1000*t)|0.2*sin(2*PI*1200*t)"
$ff -f lavfi -i "aevalsrc='$MUSIC':s=44100:d=2" -c:a pcm_f32le /tmp/music44.wav
$ff -f lavfi -i "aevalsrc='$VOICE':s=22050:d=1" -c:a pcm_f32le /tmp/voice22.wav
$ff -f lavfi -i "aevalsrc='$TONES':c=5.1:s=48000:d=0.5" -c:a pcm_f32le /tmp/tones6.wav
$ff -f lavfi -i "aevalsrc='$TONES|0.2*sin(2*PI*1400*t)|0.2*sin(2*PI*1600*t)':c=7.1:s=48000:d=0.5" -c:a pcm_f32le /tmp/tones8.wav
$ff -f lavfi -i "color=red:s=16x16" -frames:v 1 /tmp/cover.png
PIC=$(python3 -c '
import struct,base64
p=open("/tmp/cover.png","rb").read(); m=b"image/png"
print(base64.b64encode(struct.pack(">II",3,len(m))+m+struct.pack(">IIIIII",0,16,16,24,0,len(p))+p).decode())')
TAGS=(-metadata title="Señal" -metadata artist=Tela -metadata album=Fixtures -metadata track=3/12 -metadata "METADATA_BLOCK_PICTURE=$PIC")
$ff -i /tmp/music44.wav -page_duration 250000 -c:a libvorbis -q:a 4 "${TAGS[@]}" music.ogg
$ff -i /tmp/voice22.wav -page_duration 250000 -c:a libvorbis -q:a 0 voice.ogg
$ff -i /tmp/tones6.wav -page_duration 250000 -c:a libvorbis -q:a 1 surround51.ogg
$ff -i /tmp/tones8.wav -page_duration 250000 -c:a libvorbis -q:a 1 surround71.ogg

# The references: 2048 frames of float samples from the frame 16,384 on, of
# ffmpeg's own decoder.
for f in music voice; do
  $ff -c:a vorbis -i $f.ogg -af atrim=start_sample=16384:end_sample=18432 -f f32le $f.f32
done
```

ffmpeg cannot make what `synthetic_test.go` covers (floors of type 0, residues
of type 0, vectors of lookup type 2, submaps). The test writes those streams,
and libvorbis (its wrapper in ffmpeg) decoded them: 512 frames from the frame
5,000 on.

```bash
go test -run Synthetic . -artifacts -outputdir /tmp/synthetic
for f in $(find /tmp/synthetic -name '*.ogg'); do
  $ff -c:a libvorbis -i $f -af atrim=start_sample=5000:end_sample=5512 -f f32le $(basename $f .ogg).f32
done
```
