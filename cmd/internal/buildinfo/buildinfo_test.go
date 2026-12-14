package buildinfo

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
	b := Describe(info)
	if b.Label() != "1234567890ab" || b.Revision != "1234567890abcdef" || b.Modified ||
		b.Go != info.GoVersion || b.OS != "linux" || b.Arch != "amd64" ||
		b.Modules["sdk"] != "v1.2.0" || b.Modules["audio"] != "fork@v1.1.0" {
		t.Fatal(b)
	}
	info.Settings = append(info.Settings, debug.BuildSetting{Key: "vcs.modified", Value: "true"})
	info.Deps[1].Replace = &debug.Module{Path: "/home/user/private"}
	info.Deps = append(info.Deps, &debug.Module{Path: "workspace", Version: "(devel)"})
	b = Describe(info)
	if !b.Modified || b.Label() != "1234567890ab+dirty+local" || b.Modules["audio"] != "local" || b.Modules["workspace"] != "local" {
		t.Fatal(b)
	}
	if got := Describe(&debug.BuildInfo{}).Label(); got != "dev" {
		t.Fatal(got)
	}
}
