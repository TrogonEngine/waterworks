//go:build dev

package main

import (
	"math"
	"strconv"
	"testing"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

func TestBenchRoutes(t *testing.T) {
	t.Chdir("../..")
	for room := 1; room <= 8; room++ {
		d := development{}
		d.bench.room = strconv.Itoa(room)
		if err := d.prepareBench(); err != nil {
			t.Fatal(err)
		}
		sim, err := session.New(d.seed(), settings.Defaults("en"))
		if err != nil {
			t.Fatal(err)
		}
		pilot := autopilot.Pilot{Session: sim, Step: sim.Step}
		err = pilot.Run(*d.route, false)
		pos := sim.Position()
		sim.Close()
		if err != nil {
			t.Fatal(room, err)
		}
		want := [...][2]float64{{0, 3.2}, {-1.2, -13}, {0, -31.6}, {-13.6, -34.4}, {28.2, -32.74}, {-10.6, -55.8}, {9.83, -54.18}, {6.45, 22}}[room-1]
		if math.Hypot(float64(pos[0])-want[0], float64(pos[2])-want[1]) > .06 {
			t.Fatalf("room %d: arrived at %v, want %v", room, pos, want)
		}
		t.Log(room, pos)
	}
	for _, v := range []string{"0", "9", "../bad"} {
		d := development{}
		d.bench.room = v
		if d.prepareBench() == nil {
			t.Fatal(v)
		}
	}
}

func TestBenchPercentiles(t *testing.T) {
	var values []int64
	for i := 1000; i >= 1; i-- {
		values = append(values, int64(i))
	}
	r := summarize(values, []int64{1, 3, 2}, []int64{48})
	if r["period_p99_ns"] != 990 || r["period_p999_ns"] != 999 || r["period_max_ns"] != 1000 || r["tick_p99_ns"] != 3 || r["draws_p99"] != 48 {
		t.Fatal(r)
	}
	r = summarize([]int64{16666667, 16666667, 36000000}, nil, nil)
	if r["hitches_over_33ms"] != 1 || r["paced_per_mille"] != 666 {
		t.Fatal(r)
	}
}

func TestBenchGalleryStress(t *testing.T) {
	t.Chdir("../..")
	d := development{}
	d.bench.room = "refgame.stress.scripts"
	if err := d.prepareBench(); err != nil {
		t.Fatal(err)
	}
	s, err := session.New(d.seed(), settings.Defaults("en"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := autopilot.Pilot{Session: s, Step: s.Step}
	if err = p.Run(*d.route, false); err != nil {
		t.Fatal(err)
	}
	g, err := s.StartGalleryStress()
	if err != nil {
		t.Fatal(err)
	}
	if g.Live() != 0 {
		t.Fatal("markers already counted before first tick")
	}
	for range 3 {
		if err = p.Wait(20); err != nil {
			t.Fatal(err)
		}
		if g.Live() != 5000 {
			t.Fatal("missing markers", g.Live())
		}
	}
}
