# Music playback fixture

`music.ogg` is a synthetic stereo signal for the game tests, generated from
sine waves with no sampled material. It contains 12,000 frames at 48 kHz.
The Linux recovery test identifies the left channel at 440 Hz and the
right channel at 660 Hz. The development music test uses its full duration
and an internal loop region.

To regenerate in this directory with FFmpeg and libvorbis, write to a fresh path
or move the original aside first.

```sh
ffmpeg -f lavfi -i 'aevalsrc=0.125*sin(2*PI*440*t)|0.125*sin(2*PI*660*t):s=48000:d=0.25' \
  -map_metadata -1 -flags:a +bitexact -fflags +bitexact -c:a libvorbis -q:a 4 music.ogg
```
