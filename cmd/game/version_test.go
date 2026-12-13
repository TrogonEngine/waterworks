package main

import (
	"runtime/debug"
	"testing"
)

func TestBuildReport(t *testing.T) {
	info := &debug.BuildInfo{
		GoVersion: "go1.27.1",
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "1234567890abcdef"},
			{Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"},
		},
		Deps: []*debug.Module{
			{Path: "sdk", Version: "v1.2.0"},
			{Path: "audio", Version: "v1.0.0", Replace: &debug.Module{Path: "fork", Version: "v1.1.0"}},
		},
	}
	b := describeBuild(info)
	if b.label() != "1234567890ab" || b.Revision != "1234567890abcdef" || b.Modified ||
		b.Go != info.GoVersion || b.OS != "linux" || b.Arch != "amd64" ||
		b.Modules["sdk"] != "v1.2.0" || b.Modules["audio"] != "fork@v1.1.0" {
		t.Fatal(b)
	}
	info.Settings = append(info.Settings, debug.BuildSetting{Key: "vcs.modified", Value: "true"})
	info.Deps[1].Replace = &debug.Module{Path: "/home/user/private"}
	info.Deps = append(info.Deps, &debug.Module{Path: "workspace", Version: "(devel)"})
	b = describeBuild(info)
	if !b.Modified || b.label() != "1234567890ab+dirty+local" || b.Modules["audio"] != "local" || b.Modules["workspace"] != "local" {
		t.Fatal(b)
	}
	if got := describeBuild(&debug.BuildInfo{}).label(); got != "dev" {
		t.Fatal(got)
	}
}

func TestMenuBuildLabel(t *testing.T) {
	g := newNullGame(t, "en")
	g.buildLabel = "1234567890ab"
	g.step()
	if g.host.Panel.Subtitle != g.buildLabel {
		t.Fatal(g.host.Panel.Subtitle)
	}
}
