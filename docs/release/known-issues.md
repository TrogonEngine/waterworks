# Known issues

| Issue | Who meets it | What to do |
| --- | --- | --- |
| The game does not start on musl systems such as Alpine | Alpine, Void musl | None. Use a glibc distribution or container |
| On GNOME, XWayland fails before the first frame | GNOME with `-platform x11` or `WAYLAND_DISPLAY` unset | Start it normally: Wayland is the default |
| X11 pointer lock turns the camera by itself at fractional scales such as 150% | X11 desktops with fractional scaling | Use Wayland, or an integer scale |
| Frames alternate between short and long intervals at 60 Hz with vsync | Seen on virtual displays; physical ones are unmeasured | None known |
| A controller is not found | Users without access to `/dev/input/event*` | Install the distribution's `steam-devices` package, or a udev rule with `TAG+="uaccess"` |
| A controller shows wrong buttons | Pads missing from the [small mapping list](../../cmd/internal/gamepad/mappings.txt) | Rebind them in Settings → Controls → Gamepad |
| In the browser demo a controller does nothing | Pads the browser gives no "standard" mapping | None. Use the keyboard and mouse, or the desktop version |
| The browser demo is silent when played with a controller alone | Browsers that do not count a controller button as a gesture | Click the page or press a key once |
| With Steam running, its virtual pad hides the physical one | Steam users | Configure the pad in Steam, or quit Steam |
| Suspend and lid events are not seen without logind | Systems without systemd or elogind | Pause before closing the lid |
| Small integrated GPUs such as Intel UHD Graphics draw the Default preset at 21 to 59 frames a second | Laptops and desktops without a graphics card | Use the Low preset, which a first launch picks on them |
| Without a graphics card the game is slow | Virtual machines, missing drivers | Install the Vulkan driver. The game names the driver it found |
| Japanese and Chinese glyphs come from system fonts in single `.ttf` or `.otf` files; collections (`.ttc`) are skipped | Nobody yet: the game ships in English and Portuguese | — |
| The colour output is SDR sRGB | HDR monitors | None planned for 1.0 |
