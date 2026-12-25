// Package traversal checks which controller settings let the player climb
// the sluice stairs while keeping both approaches to the ledge blocked.
package traversal

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/trogonengine/trogon/playtest/experiment"
	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/rooms"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

const (
	stepLimit = 300
	seed      = 42
)

type Range struct {
	MinCM int `json:"min_cm"`
	MaxCM int `json:"max_cm"`
}

type Outcome struct {
	Action string  `json:"action"`
	RiseM  float32 `json:"rise_m"`
	EndZM  float32 `json:"end_z_m"`
}

type Route struct {
	Name      string                       `json:"name"`
	Goal      string                       `json:"goal"`
	Matches   []Range                      `json:"matching_ranges"`
	StartTick uint64                       `json:"start_tick"`
	StartHash string                       `json:"start_hash"`
	Samples   []experiment.Sample[Outcome] `json:"samples,omitempty"`
}

type Result struct {
	Parameter     string  `json:"parameter"`
	Seed          uint64  `json:"seed"`
	ContentHash   string  `json:"level_hash"`
	MinCM         int     `json:"min_cm"`
	MaxCM         int     `json:"max_cm"`
	Runs          int     `json:"runs"`
	PassingRanges []Range `json:"passing_ranges"`
	Routes        []Route `json:"routes"`
}

func (r Result) Summary() string {
	if len(r.PassingRanges) == 0 {
		return fmt.Sprintf("No setting meets all %d goals · %d runs", len(r.Routes), r.Runs)
	}
	var pieces []string
	for _, part := range r.PassingRanges {
		s := fmt.Sprint(part.MinCM)
		if part.MinCM != part.MaxCM {
			s += fmt.Sprintf("–%d", part.MaxCM)
		}
		pieces = append(pieces, s)
	}
	return fmt.Sprintf("%s cm meets all %d goals · %d runs", strings.Join(pieces, ", "), len(r.Routes), r.Runs)
}

func ranges(n, start int, ok func(int) bool) []Range {
	out := []Range{}
	for i := 0; i < n; {
		if !ok(i) {
			i++
			continue
		}
		first := i
		for i++; i < n && ok(i); i++ {
		}
		out = append(out, Range{start + first, start + i - 1})
	}
	return out
}

// Run uses the authored level embedded in the binary.
func Run(ctx context.Context, minCM, maxCM int) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	src, err := rooms.Sources()
	if err != nil {
		return Result{}, err
	}
	return RunLevel(ctx, minCM, maxCM, src)
}

// RunLevel uses a private simulation and cache. Supply a stable bundle for
// the duration of the call, including unsaved scene bytes if desired.
// The two passes for every approach must agree on every tick.
func RunLevel(ctx context.Context, minCM, maxCM int, src *rooms.Bundle) (Result, error) {
	return RunWithProgress(ctx, minCM, maxCM, src, nil)
}

// RunWithProgress calls progress after each complete, repeatable route.
func RunWithProgress(ctx context.Context, minCM, maxCM int, src *rooms.Bundle, progress func(string, int)) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if minCM < 0 || maxCM > 100 || minCM > maxCM {
		return Result{}, fmt.Errorf("expected 0 <= min <= max <= 100 cm")
	}
	if src == nil || len(src.Scenes) == 0 {
		return Result{}, fmt.Errorf("missing level")
	}
	level := *src
	level.Cache = nil
	level.Stock = nil
	result := Result{Parameter: "step_height_cm", Seed: seed, ContentHash: fmt.Sprintf("%x", rooms.ContentHash(src)), MinCM: minCM, MaxCM: maxCM}
	plan := experiment.Plan{Min: minCM, Max: maxCM, MaxSteps: stepLimit}
	for _, path := range []struct {
		name, goal string
		x          float32
	}{
		{"stairs", "climb", -1.2}, {"ledge_front", "stop", -.2}, {"ledge_side", "stop", -.3},
	} {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		route, err := runRoute(ctx, plan, &level, path.x, path.goal)
		if err != nil {
			return Result{}, fmt.Errorf("%s: %w", path.name, err)
		}
		route.Name = path.name
		result.Routes = append(result.Routes, route)
		result.Runs += 2 * len(route.Samples)
		if progress != nil {
			progress(route.Name, result.Runs)
		}
	}
	result.PassingRanges = ranges(maxCM-minCM+1, minCM, func(i int) bool {
		for _, r := range result.Routes {
			if r.Samples[i].Observed.Action != r.Goal {
				return false
			}
		}
		return true
	})
	return result, nil
}

func runRoute(ctx context.Context, plan experiment.Plan, level *rooms.Bundle, x float32, goal string) (route Route, err error) {
	s, err := session.NewLevel(seed, settings.Defaults("en"), level)
	if err != nil {
		return Route{}, err
	}
	defer func() { err = errors.Join(err, s.Close()) }()
	if err = approach(ctx, s, x); err != nil {
		return Route{}, err
	}
	cp, err := s.Checkpoint()
	if err != nil {
		return Route{}, err
	}
	route = Route{StartTick: s.Tick(), StartHash: fmt.Sprintf("%016x", s.Hash()), Goal: goal}
	route.Samples, err = experiment.Sweep(ctx, plan, &probe{Session: s, cp: cp, stairs: x == -1.2})
	if err != nil {
		return Route{}, err
	}
	route.Matches = ranges(len(route.Samples), plan.Min, func(i int) bool { return route.Samples[i].Observed.Action == goal })
	return route, nil
}

// Follow the same route as the movement regression tests. All approaches
// start from a prepared scene reached by playing ordinary input frames.
func approach(ctx context.Context, s *session.Session, x float32) error {
	step := func(f session.Frame) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return s.Step(f)
	}
	for _, leg := range []struct {
		ticks int
		input session.Frame
	}{
		{56, session.Frame{Forward: 1, Run: true}},
		{40, session.Frame{Right: 1, Run: true}},
		{1, session.Frame{Yaw: math.Pi / 2}},
		{1, session.Frame{Interact: true}},
		{21, session.Frame{}},
		{1, session.Frame{Yaw: -math.Pi / 2}},
		{40, session.Frame{Right: -1, Run: true}},
		{22, session.Frame{Forward: 1, Run: true}},
		{60, session.Frame{}},
		{48, session.Frame{Forward: 1, Run: true}},
	} {
		for range leg.ticks {
			f := leg.input
			f.Tick = s.Tick() + 1
			if err := step(f); err != nil {
				return err
			}
		}
	}
	if p := s.Position(); !s.Hall().Powered || p[2] > -5 || p[1] < -.05 {
		return fmt.Errorf("could not reach sluice at tick %d, position %v", s.Tick(), p)
	}
	pilot := autopilot.Pilot{Session: s, Step: step}
	for _, pt := range [][2]float32{{-1.2, -6.45}, {-1.2, -20.45}, {x, -20.45}} {
		if err := pilot.Walk(pt[0], pt[1], true, 500); err != nil {
			return err
		}
	}
	return nil
}

type probe struct {
	*session.Session
	cp           session.Checkpoint
	stairs       bool
	startY, high float32
	steps        int
}

func (p *probe) Restore() error { return p.Session.Restore(p.cp) }
func (p *probe) Configure(value int) error {
	p.steps = 0
	p.startY = p.Position()[1]
	p.high = p.startY
	return p.SetStepHeight(float32(value) / 100)
}

func (p *probe) Step() (Outcome, bool, error) {
	if err := p.Session.Step(session.Frame{Tick: p.Tick() + 1, Forward: 1, Run: true}); err != nil {
		return Outcome{}, false, err
	}
	p.steps++
	pos := p.Position()
	y, z := pos[1], pos[2]
	p.high = max(p.high, y)
	if p.steps < stepLimit && !(p.stairs && z < -23.3) {
		return Outcome{}, false, nil
	}
	// Unusual motion (e.g. falling off the map) cannot count as a stop.
	result := Outcome{Action: "inconclusive", RiseM: p.high - p.startY, EndZM: z}
	switch {
	case p.stairs && y >= -3.35 && z <= -23.3:
		result.Action = "climb"
	case p.stairs:
		result.Action = "incomplete"
	case result.RiseM >= .44 && z <= -22.4:
		result.Action = "climb"
	case math.Abs(float64(z+22.1)) <= .02 && result.RiseM <= .1 && math.Abs(float64(y-p.startY)) <= .01:
		result.Action = "stop"
	}
	return result, true, nil
}
