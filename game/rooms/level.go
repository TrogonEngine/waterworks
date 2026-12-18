package rooms

import (
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"uuid"
)

//go:embed *.scene *.scene.meta *.prefab *.prefab.meta
var files embed.FS

// Sources resolves the level's ordered additive scene list by GUID. A
// stale reference or repeated room is an error, never an invisible floor.
func Sources() (*Bundle, error) { return Resolve(Level(), files) }

// SourceFiles is the directory Sources reads besides [Level]: the scene
// and prefab files of game/rooms and their sidecars.
func SourceFiles() fs.FS { return files }

// ErrNotLevel means the scene has no waterworks.level component.
// A declared level with invalid or missing rooms returns a different error.
var ErrNotLevel = errors.New("scene has no waterworks.level component")

// Resolve combines the open document with its neighbouring scene files.
// Only fixed directory entries are read. GUIDs never become paths.
func Resolve(data []byte, source fs.FS) (*Bundle, error) {
	return ResolveEdits(data, source, nil)
}

// ResolveEdits applies editor snapshots, by file name, in place of the
// files of source: prefabs before hashing prefab inputs for Play, and
// room scenes (an agent's workspace, run before it merges). Only assets
// with an existing GUID sidecar participate.
func ResolveEdits(data []byte, source fs.FS, edits map[string][]byte) (*Bundle, error) {
	var level struct {
		Entities []struct {
			ID         uuid.UUID
			Components struct {
				Level json.RawMessage `json:"waterworks.level"`
			}
		}
	}

	if err := json.Unmarshal(data, &level); err != nil {
		return nil, err
	}
	var root uuid.UUID
	var component json.RawMessage
	for _, e := range level.Entities {
		if e.Components.Level != nil {
			if component != nil {
				return nil, fmt.Errorf("duplicate waterworks.level")
			}
			root = e.ID
			component = e.Components.Level
		}
	}
	if component == nil {
		return nil, ErrNotLevel
	}
	var levelData struct{ Rooms []uuid.UUID }
	if err := json.Unmarshal(component, &levelData); err != nil {
		return nil, fmt.Errorf("waterworks.level: %w", err)
	}
	ids := levelData.Rooms
	if len(ids) == 0 {
		return nil, fmt.Errorf("level has no additive rooms")
	}
	bundle, names, err := readSources(source, edits)
	if err != nil {
		return nil, err
	}
	bundle.SceneIDs = append([]uuid.UUID{root}, ids...)
	out := [][]byte{data}
	for _, id := range ids {
		name := names[id]
		if name == "" || bundle.prefabs[id] != nil {
			return nil, fmt.Errorf("unknown or repeated scene %s", id)
		}
		b, edited := edits[name]
		if !edited {
			b, err = fs.ReadFile(source, name)
		}
		if err != nil {
			return nil, err
		}
		bundle.RoomFiles = append(bundle.RoomFiles, name)
		out = append(out, b)
		delete(names, id)
	}
	bundle.Scenes = out
	return bundle, nil
}

// PrefabLibrary reads a standalone prefab's neighbours without requiring a level.
func PrefabLibrary(source fs.FS) (*Bundle, error) {
	b, _, err := readSources(source, nil)
	return b, err
}

func readSources(source fs.FS, edits map[string][]byte) (*Bundle, map[uuid.UUID]string, error) {
	entries, err := fs.ReadDir(source, ".")
	if err != nil {
		return nil, nil, err
	}
	names := map[uuid.UUID]string{}
	bundle := &Bundle{PrefabFiles: map[string]uuid.UUID{}, prefabs: make(map[uuid.UUID][]byte)}
	h := sha256.New()
	for _, entry := range entries {
		isPrefab := strings.HasSuffix(entry.Name(), ".prefab.meta")
		if !isPrefab && !strings.HasSuffix(entry.Name(), ".scene.meta") {
			continue
		}
		b, err := fs.ReadFile(source, entry.Name())
		if err != nil {
			return nil, nil, err
		}
		var m struct{ GUID uuid.UUID }
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, nil, err
		}
		if names[m.GUID] != "" || m.GUID == (uuid.UUID{}) {
			return nil, nil, fmt.Errorf("invalid or duplicate scene GUID %s", m.GUID)
		}
		name := strings.TrimSuffix(entry.Name(), ".meta")
		names[m.GUID] = name
		if isPrefab {
			data, edited := edits[name]
			if !edited {
				data, err = fs.ReadFile(source, name)
			}
			if err != nil {
				return nil, nil, err
			}
			bundle.prefabs[m.GUID] = data
			bundle.PrefabFiles[name] = m.GUID
			h.Write(m.GUID[:])
			sum := sha256.Sum256(data)
			h.Write(sum[:])
		}
	}
	copy(bundle.assets[:], h.Sum(nil))
	return bundle, names, nil
}

func ContentHash(sources *Bundle) [32]byte {
	h := sha256.New()
	h.Write(sources.assets[:])
	for _, b := range sources.Scenes {
		sum := sha256.Sum256(b)
		h.Write(sum[:])
	}
	return [32]byte(h.Sum(nil))
}
