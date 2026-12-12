package main

// The Windows build embeds the engine's application manifest (per-monitor
// DPI v2, long paths, UTF-8 code page, common controls) from the .syso
// files this writes. See tools/winmanifest.
//go:generate go run github.com/trogonengine/trogon/tools/winmanifest -name god3.headless
