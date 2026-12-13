# HUD text and gamma checks

[The HUD test](../cmd/headless/text_hud_test.go) loads the English and Brazilian Portuguese versions of the north door objective and airlock caption. It checks that the tilde and cedilla add visible ink by comparing the Portuguese image with a second rendering that omits each mark in turn.

Run from the Waterworks checkout on Linux. Adjust the Vulkan ICD path for your distribution. The test always runs the software renderer and adds Vulkan when requested.

```sh
out=$(mktemp -d)
VK_DRIVER_FILES=/usr/share/vulkan/icd.d/lvp_icd.x86_64.json \
  GOD3_GOLDEN_BACKENDS=vulkan GOD3_GOLDEN_OUT="$out" \
  GOWORK=off CGO_ENABLED=0 go test -v -count=1 ./cmd/headless -run '^TestGoldenTextHUD$'
ls "$out"
```

Each backend produces six PNGs. The test uses both RGBA8 UNORM and RGBA8 sRGB output to exercise conversion in the shader and by the render target. It checks every pixel of the 480 × 270 image, including the transparent gap between the two rows. The underlying black scene uses 75% resolution. The HUD stays at native resolution.

| Capture | Scene filter | Reference |
| --- | --- | --- |
| `m3-text-hud-en` | Off | English HUD texture |
| `m3-text-hud-pt-BR` | FXAA | Portuguese HUD texture |
| `m3-text-gamma` | FXAA | Portuguese HUD decoded to linear RGB, multiplied by 127/255, then encoded to sRGB |

On 13 December 2026, the software renderer and Vulkan lavapipe (Mesa 26.2.8, LLVM 22.1.8) reproduced every full-opacity pixel exactly. The maximum faded-channel difference was zero on software and one level on lavapipe, within the two-level tolerance. Removing the tilde and cedilla reduced red intensity by more than 16 levels at 60 and 29 pixels respectively.

The reference is calculated at runtime from the game's rasterized HUD. Approval of the typography and stored reference images still requires visual review. This test does not cover signed distance fields on world geometry.

The same checks passed on an RTX 3070 Ti with Vulkan driver 620.85.02. Both surface formats matched the opaque HUD exactly, with a maximum error of one level on the linear fade. A null-only build can check PNG encoding and dimensions. It rejects a required pixel comparison or reference update because the null device produces blank frames.
