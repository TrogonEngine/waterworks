// Package settings persists user preferences for The Waterworks.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/game/input"
)

const (
	AppID    = "io.github.cssbruno.Waterworks"
	version  = 1
	maxBytes = 1 << 20
)

// Preferences is the version-one user profile. Gains range from 0 to 1.
// It stays comparable, so a menu can keep a copy to return to.
type Preferences struct {
	Video
	Access
	Bindings       input.Bindings `json:"bindings"`
	StickDeadzone  float32        `json:"stick_deadzone"`
	AntiAliasing   string         `json:"anti_aliasing"`
	UIScale        float32        `json:"ui_scale"`
	Preset         string         `json:"preset"`
	Language       string         `json:"language"`
	Master         float32        `json:"master"`
	Music          float32        `json:"music"`
	SFX            float32        `json:"sfx"`
	Voice          float32        `json:"voice"`
	UI             float32        `json:"ui"`
	MuteUnfocused  bool           `json:"mute_unfocused"`
	PauseUnfocused bool           `json:"pause_unfocused"`
	Sensitivity    float32        `json:"sensitivity"`
	InvertY        bool           `json:"invert_y"`
	VSync          bool           `json:"vsync"`
}

// Video holds the display and picture settings the video pages apply at
// once and revert unless the player keeps them.
type Video struct {
	Fullscreen bool `json:"fullscreen"`
	// Monitor is the name of the monitor to fill. Empty means the one the
	// window is on.
	Monitor string `json:"monitor"`
	// ResolutionScale is .5, .75 or 1. Zero leaves it to the preset.
	ResolutionScale float32 `json:"resolution_scale"`
	// FrameCap and BatteryCap are frames a second, zero for no cap.
	FrameCap           int  `json:"frame_cap"`
	BatteryCap         int  `json:"battery_cap"`
	Shadows            bool `json:"shadows"`
	SSAO               bool `json:"ssao"`
	Bloom              bool `json:"bloom"`
	HardwareRayQueries bool `json:"hardware_ray_queries"`
	GeometryStreaming  bool `json:"geometry_streaming"`
	VirtualTextures    bool `json:"virtual_textures"`
	// Brightness offsets the exposure, from -1 to +1 EV.
	Brightness float32 `json:"brightness"`
}

// Access holds the accessibility settings.
type Access struct {
	SubtitleSize       float32 `json:"subtitle_size"` // 1, 1.5 or 2
	SubtitleBackground bool    `json:"subtitle_background"`
	Captions           bool    `json:"captions"`
	ReducedMotion      bool    `json:"reduced_motion"`
	ToggleRun          bool    `json:"toggle_run"`
	ToggleInteract     bool    `json:"toggle_interact"`
}

// FrameCaps lists the selectable frame caps. Zero means no cap.
func FrameCaps() [5]int { return [...]int{0, 30, 60, 120, 144} }

// ResolutionScales lists the selectable 3D scales. Zero follows the preset.
func ResolutionScales() [4]float32 { return [...]float32{0, .5, .75, 1} }

// SubtitleSizes lists the selectable subtitle sizes.
func SubtitleSizes() [3]float32 { return [...]float32{1, 1.5, 2} }

// Languages lists the shipped locales.
func Languages() [2]string { return [...]string{"en", "pt-BR"} }

// Defaults takes the language selected at first launch.
func Defaults(language string) Preferences {
	return Preferences{
		Video:    Video{BatteryCap: 30, Shadows: true, SSAO: true, Bloom: true},
		Access:   Access{SubtitleSize: 1, SubtitleBackground: true, Captions: true},
		Bindings: input.DefaultBindings(), StickDeadzone: .12,
		AntiAliasing: "auto", UIScale: 1, Preset: "Default", Language: language, Master: 1, Music: 1, SFX: 1, Voice: 1, UI: 1, MuteUnfocused: true, PauseUnfocused: true, Sensitivity: 1, VSync: true,
	}
}

// choice keeps a listed value and ignores any other.
func choice[T comparable](raw json.RawMessage, dst *T, allowed ...T) {
	var v *T
	if json.Unmarshal(raw, &v) != nil || v == nil {
		return
	}
	for _, a := range allowed {
		if *v == a {
			*dst = a
		}
	}
}

func between(raw json.RawMessage, dst *float32, low, high float32) {
	var v *float32
	if json.Unmarshal(raw, &v) == nil && v != nil && *v >= low && *v <= high {
		*dst = *v
	}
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
	p, err := Decode(data, defaults)
	if errors.Is(err, ErrCorrupt) {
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
	return p, "", err
}

// ErrCorrupt reports settings that hold no usable field at all.
var ErrCorrupt = errors.New("settings: not a settings file")

// Decode reads encoded settings over the defaults and keeps valid fields
// independently. With an error it returns the defaults.
func Decode(data []byte, defaults Preferences) (Preferences, error) {
	var fields map[string]json.RawMessage
	var v int
	if len(data) > maxBytes || json.Unmarshal(data, &fields) != nil || json.Unmarshal(fields["version"], &v) != nil || v < 1 {
		return defaults, ErrCorrupt
	}
	if v > version {
		return defaults, fmt.Errorf("settings version %d is newer than %d", v, version)
	}
	p := defaults
	for key, dst := range map[string]*bool{
		"mute_unfocused": &p.MuteUnfocused, "pause_unfocused": &p.PauseUnfocused, "invert_y": &p.InvertY, "vsync": &p.VSync,
		"fullscreen": &p.Fullscreen, "shadows": &p.Shadows, "ssao": &p.SSAO, "bloom": &p.Bloom,
		"hardware_ray_queries": &p.HardwareRayQueries, "geometry_streaming": &p.GeometryStreaming, "virtual_textures": &p.VirtualTextures,
		"subtitle_background": &p.SubtitleBackground, "captions": &p.Captions, "reduced_motion": &p.ReducedMotion,
		"toggle_run": &p.ToggleRun, "toggle_interact": &p.ToggleInteract,
	} {
		choice(fields[key], dst, false, true)
	}
	for key, dst := range map[string]*float32{"master": &p.Master, "music": &p.Music, "sfx": &p.SFX, "ui": &p.UI, "voice": &p.Voice} {
		between(fields[key], dst, 0, 1)
	}
	between(fields["sensitivity"], &p.Sensitivity, .1, 10)
	between(fields["stick_deadzone"], &p.StickDeadzone, .04, .5)
	between(fields["brightness"], &p.Brightness, -1, 1)
	choice(fields["ui_scale"], &p.UIScale, 1, 1.25, 1.5)
	scales, sizes, caps, languages := ResolutionScales(), SubtitleSizes(), FrameCaps(), Languages()
	choice(fields["resolution_scale"], &p.ResolutionScale, scales[:]...)
	choice(fields["subtitle_size"], &p.SubtitleSize, sizes[:]...)
	choice(fields["frame_cap"], &p.FrameCap, caps[:]...)
	choice(fields["battery_cap"], &p.BatteryCap, caps[:]...)
	choice(fields["anti_aliasing"], &p.AntiAliasing, "auto", "off", "fxaa", "msaa4x")
	choice(fields["preset"], &p.Preset, "Low", "Default", "High")
	choice(fields["language"], &p.Language, languages[:]...)
	var monitor string
	if json.Unmarshal(fields["monitor"], &monitor) == nil && len(monitor) <= 256 && utf8.ValidString(monitor) {
		p.Monitor = monitor
	}
	bindings := p.Bindings
	if raw := fields["bindings"]; raw != nil && json.Unmarshal(raw, &bindings) == nil {
		p.Bindings = bindings
	}
	return p, nil
}

// Encode returns the settings as [Decode] reads them.
func (p Preferences) Encode() ([]byte, error) {
	data, err := json.MarshalIndent(struct {
		Version int `json:"version"`
		Preferences
	}{version, p}, "", "  ")
	return append(data, '\n'), err
}

// Save writes settings.json in the directory returned by core.PreparePaths.
func (p Preferences) Save(dir string) error {
	data, err := p.Encode()
	if err != nil {
		return err
	}
	return core.WriteFileAtomic(filepath.Join(dir, "settings.json"), data)
}
