# Music playback fixture

`music.ogg` contains 12,000 synthetic stereo frames at 48 kHz. Recovery tests identify the left channel at 440 Hz and the right at 660 Hz.

To regenerate it here, move the original aside and run FFmpeg with libvorbis.

```sh
ffmpeg -f lavfi -i 'aevalsrc=0.125*sin(2*PI*440*t)|0.125*sin(2*PI*660*t):s=48000:d=0.25' \
  -map_metadata -1 -flags:a +bitexact -fflags +bitexact -c:a libvorbis -q:a 4 music.ogg
```
