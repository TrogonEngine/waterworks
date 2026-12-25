package main

import (
	"bytes"
	"fmt"
	"go/format"
	"math"
	"strings"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	store "github.com/trogonengine/trogon/core/world"
)

// Resolve markers against the same transform hierarchy as the game.
// Emit pure accessors: no files, mutable tables or JSON on the tick path.
func hubSource(data []byte) ([]byte, error) {
	types := world.NewTypes()
	for _, ct := range world.EngineTypes() {
		if err := types.Add(ct); err != nil {
			return nil, err
		}
	}
	sc, err := world.ParseScene(data, types, world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	s := store.NewStore(types)
	if _, err := world.Instantiate(s, sc, core.ScenePersist); err != nil {
		return nil, err
	}
	byName := map[string]world.Entity{}
	for i := range s.Len() {
		e := s.At(i)
		n, ok := s.Get(e, world.NameComponentID).(*world.Name)
		if !ok {
			continue
		}
		name := n.Text.String()
		if _, exists := byName[name]; exists {
			return nil, fmt.Errorf("duplicate hub name %q", name)
		}
		byName[name] = e
	}
	var src bytes.Buffer
	src.WriteString("// Code generated from room3.batch.json by game/internal/gen. DO NOT EDIT.\n\npackage rooms\n")
	for _, group := range []struct {
		prefix, fn string
		count      int
	}{
		{"pump loop ", "PumpPosition", 3},
		{"tender stop ", "PatrolPosition", 6},
	} {
		seen := map[[3]float32]bool{}
		fmt.Fprintf(&src, "\n// %s returns the world position of %si.\nfunc %s(i int) [3]float32 {\nreturn [...][3]float32{\n", group.fn, group.prefix, group.fn)
		for i := range group.count {
			name := fmt.Sprint(group.prefix, i)
			e, ok := byName[name]
			if !ok {
				return nil, fmt.Errorf("missing %s", name)
			}
			delete(byName, name)
			parent, _ := s.Get(e, world.ParentComponentID).(*world.Parent)
			tr, ok := world.WorldTransform(s, e)
			if !ok {
				return nil, fmt.Errorf("%s missing transform", name)
			}
			p := tr.Position
			if seen[p] || !(p[0] >= -12 && p[0] <= 12 && p[1] >= -4.5 && p[1] <= 4.5 && p[2] >= -44.4 && p[2] <= -24.4) {
				return nil, fmt.Errorf("%s duplicate or outside hub: %v", name, p)
			}
			seen[p] = true
			if group.prefix == "pump loop " {
				pump, ok := byName[fmt.Sprint("pump ", i)]
				if !ok || parent == nil || parent.Entity != s.ID(pump) || !s.Has(pump, world.TransformComponentID) {
					return nil, fmt.Errorf("%s must follow pump %d", name, i)
				}
			} else if parent != nil || p[1] != -4.5 || !gridPoint(p[0], 11.5, 47) || !gridPoint(p[2], 43.9, 39) {
				return nil, fmt.Errorf("%s must be a root on the hub navigation grid: %v", name, p)
			}
			fmt.Fprintf(&src, "{%g, %g, %g},\n", p[0], p[1], p[2])
		}
		for name := range byName {
			if strings.HasPrefix(name, group.prefix) {
				return nil, fmt.Errorf("unexpected %s", name)
			}
		}
		src.WriteString("}[i]\n}\n")
	}
	return format.Source(src.Bytes())
}

// Session samples a half-metre grid. Allow only float32 rounding noise.
func gridPoint(v, offset float32, count int) bool {
	n := float64(v+offset) * 2
	cell := math.Round(n)
	return cell >= 0 && cell < float64(count) && math.Abs(n-cell) < 1e-5
}
