// Package settings persists user preferences for The Waterworks.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/trogonengine/core"
)

const (
	AppID    = "io.github.cssbruno.Waterworks"
	version  = 1
	maxBytes = 1 << 20
)

// Preferences is the version-one user profile. Gains range from 0 to 1.
type Preferences struct {
	AntiAliasing   string  `json:"anti_aliasing"`
	UIScale        float32 `json:"ui_scale"`
	Preset         string  `json:"preset"`
	Language       string  `json:"language"`
	Master         float32 `json:"master"`
	Music          float32 `json:"music"`
	SFX            float32 `json:"sfx"`
	Voice          float32 `json:"voice"`
	UI             float32 `json:"ui"`
	MuteUnfocused  bool    `json:"mute_unfocused"`
	PauseUnfocused bool    `json:"pause_unfocused"`
	Sensitivity    float32 `json:"sensitivity"`
	InvertY        bool    `json:"invert_y"`
	VSync          bool    `json:"vsync"`
}

// Defaults takes the language selected at first launch.
func Defaults(language string) Preferences {
	return Preferences{AntiAliasing: "auto", UIScale: 1, Preset: "Default", Language: language, Master: 1, Music: 1, SFX: 1, Voice: 1, UI: 1, MuteUnfocused: true, PauseUnfocused: true, Sensitivity: 1, VSync: true}
}

// Load keeps valid fields independently. A corrupt file is moved to a
// unique sibling and its new name returned for the startup log.
func Load(dir string, defaults Preferences) (Preferences, string, error) {
	name := filepath.Join(dir, "settings.json")
	f, err := os.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return defaults, "", nil
	}
	if err != nil {
		return defaults, "", err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	f.Close()
	if err != nil {
		return defaults, "", err
	}
	var fields map[string]json.RawMessage
	var v int
	if len(data) > maxBytes || json.Unmarshal(data, &fields) != nil || json.Unmarshal(fields["version"], &v) != nil || v < 1 {
		backup, err := os.CreateTemp(dir, "settings.json.corrupt-*")
		if err != nil {
			return defaults, "", err
		}
		if err = backup.Close(); err == nil {
			err = os.Rename(name, backup.Name())
		}
		if err != nil {
			os.Remove(backup.Name())
			return defaults, "", err
		}
		return defaults, backup.Name(), nil
	}
	if v > version {
		return defaults, "", fmt.Errorf("settings version %d is newer than %d", v, version)
	}
	p := defaults
	for key, dst := range map[string]*bool{"mute_unfocused": &p.MuteUnfocused, "pause_unfocused": &p.PauseUnfocused, "invert_y": &p.InvertY, "vsync": &p.VSync} {
		var b *bool
		if json.Unmarshal(fields[key], &b) == nil && b != nil {
			*dst = *b
		}
	}
	for key, dst := range map[string]*float32{"master": &p.Master, "music": &p.Music, "sfx": &p.SFX, "ui": &p.UI, "voice": &p.Voice, "sensitivity": &p.Sensitivity} {
		var value *float32
		if json.Unmarshal(fields[key], &value) != nil || value == nil {
			continue
		}
		if key == "sensitivity" {
			if *value > 0 && *value <= 10 {
				*dst = *value
			}
		} else if *value >= 0 && *value <= 1 {
			*dst = *value
		}
	}
	var scale float32
	if json.Unmarshal(fields["ui_scale"], &scale) == nil && (scale == 1 || scale == 1.25 || scale == 1.5) {
		p.UIScale = scale
	}
	var aa string
	if json.Unmarshal(fields["anti_aliasing"], &aa) == nil {
		switch aa {
		case "auto", "off", "fxaa", "msaa4x":
			p.AntiAliasing = aa
		}
	}
	var preset, locale string
	if json.Unmarshal(fields["preset"], &preset) == nil && (preset == "Low" || preset == "Default" || preset == "High") {
		p.Preset = preset
	}
	if json.Unmarshal(fields["language"], &locale) == nil && (locale == "en" || locale == "pt-BR") {
		p.Language = locale
	}
	return p, "", nil
}

// Save writes settings.json in the directory returned by core.PreparePaths.
func (p Preferences) Save(dir string) error {
	data, err := json.MarshalIndent(struct {
		Version int `json:"version"`
		Preferences
	}{version, p}, "", "  ")
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(filepath.Join(dir, "settings.json"), append(data, '\n'))
}
