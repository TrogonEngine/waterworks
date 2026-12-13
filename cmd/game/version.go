package main

import "runtime/debug"

// buildReport identifies the code linked into the client. The final file
// digest is computed separately, after linking, by deploy/playtest.
type buildReport struct {
	Revision string            `json:"revision"`
	Modified bool              `json:"modified"`
	Go       string            `json:"go"`
	OS       string            `json:"os"`
	Arch     string            `json:"arch"`
	Modules  map[string]string `json:"modules"`
}

func currentBuild() buildReport {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return buildReport{}
	}
	return describeBuild(info)
}

func describeBuild(info *debug.BuildInfo) buildReport {
	b := buildReport{Go: info.GoVersion, Modules: make(map[string]string)}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			b.Revision = s.Value
		case "vcs.modified":
			b.Modified = s.Value == "true"
		case "GOOS":
			b.OS = s.Value
		case "GOARCH":
			b.Arch = s.Value
		}
	}
	for _, dep := range info.Deps {
		version := dep.Version
		if r := dep.Replace; r != nil {
			// Local replacements contain filesystem paths. Never include
			// them (or the overridden pin) in shareable playtest reports.
			version = "local"
			if r.Version != "" {
				version = r.Path + "@" + r.Version
			}
		}
		if version == "" || version == "(devel)" {
			version = "local"
		}
		b.Modules[dep.Path] = version
	}
	return b
}

func (b buildReport) label() string {
	if b.Revision == "" {
		return "dev"
	}
	label := b.Revision[:min(12, len(b.Revision))]
	if b.Modified {
		label += "+dirty"
	}
	for _, version := range b.Modules {
		if version == "local" {
			return label + "+local"
		}
	}
	return label
}
