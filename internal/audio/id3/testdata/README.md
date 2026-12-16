# Fixtures of the ID3 reader

Tags that LAME 4.0 and FFmpeg 9.1 write, in front of 0.05 s of a sine.

| File | Commands |
|---|---|
| `cover.png` | `ffmpeg -f lavfi -i color=red:s=8x8:d=1 -frames:v 1 cover.png` |
| `ffmpeg-v23.mp3`, `ffmpeg-v24.mp3` | `ffmpeg -f lavfi -i "sine=d=0.05" -i cover.png -map 0 -map 1 -c:a libmp3lame -b:a 32k -c:v copy -id3v2_version 3 -write_id3v1 1 -metadata title="Canción nº 1" -metadata artist="Ana & Бор" -metadata album="Álbum" -metadata track=3/12 -metadata:s:v comment="Cover (front)"`, and the same with `-id3v2_version 4` |
| `lame.mp3` | the same sine as `src.wav`; `lame -b 32 --tt "Canción nº 1" --ta "Ana" --tl "Álbum" --tn 3/12 --ti cover.png --add-id3v2 src.wav` |
