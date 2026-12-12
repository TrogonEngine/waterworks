package main

import (
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
)

func (c *character) clip(name string) object {
	var samplers, channels []object
	ticks := 60
	switch name {
	case "idle", "idle_carry", "awake_idle":
		ticks = 120
	case "walk", "walk_carry":
		ticks = 44
	case "run", "run_carry":
		ticks = 28
	case "land", "land_carry":
		ticks = 8
	case "fall", "fall_carry":
		ticks = 12
	}
	times := make([]float32, 9)
	for i := range times {
		times[i] = float32(ticks*i) / 480
	}
	input := c.access(times, "SCALAR", len(times), 5126)
	c.accessors[input]["min"], c.accessors[input]["max"] = []float32{0}, []float32{times[8]}
	for i, n := range c.nodes {
		var values [][4]float32
		for k := range times {
			u := float64(k) / 8
			wave := float32(math.Sin(2 * math.Pi * u))
			reach := float32(math.Sin(math.Pi * u))
			a := float32(0)
			axis := vec{1, 0, 0}
			side := float32(1)
			if strings.HasSuffix(n.Name, "_r") {
				side = -1
			}
			switch strings.TrimSuffix(name, "_carry") {
			case "walk", "run":
				swing := float32(.39)
				if strings.HasPrefix(name, "run") {
					swing = .68
				}
				switch n.Name {
				case "thigh_l", "thigh_r":
					a = side * wave * swing
				case "knee_l", "knee_r":
					a = -max(0, side*wave) * swing
				case "arm_l", "arm_r":
					a = -side * wave * swing
				case "chest":
					a = .09 * wave
					axis = vec{0, 1, 0}
				}
			case "fall":
				if n.Name == "arm_l" || n.Name == "arm_r" {
					axis = vec{0, 0, 1}
					a = -side * float32(u) * .9
				}
			case "land":
				if n.Name == "knee_l" || n.Name == "knee_r" {
					a = -.7 * reach
				} else if n.Name == "chest" {
					a = -.35 * reach
				}
			case "idle", "awake_idle":
				if n.Name == "chest" {
					a = .032 * wave
				}
			case "talk", "chirp":
				if n.Name == "head" {
					a = .17 * wave
				}
			case "wake", "dormant":
				if n.Name == "head" {
					a = -.6
					if name == "wake" {
						a *= 1 - float32(u)
					}
				}
			case "inspect", "read":
				if n.Name == "head" {
					a = -.46 * reach
				} else if n.Name == "arm_l" {
					a = .88 * reach
				}
			case "pick_up", "put_down":
				if n.Name == "chest" {
					a = -.82 * reach
				} else if n.Name == "arm_r" {
					a = .47 * reach
				}
			case "give":
				if n.Name == "arm_l" {
					a = 1.34 * reach
				}
			case "pull_lever", "insert", "turn_switch", "turn_valve":
				if n.Name == "arm_r" {
					a = 1.3 * reach
					if name == "turn_valve" {
						a = 1.28 + .18*wave
					}
				}
				if n.Name == "hand_r" && strings.HasPrefix(name, "turn") {
					axis = vec{0, 0, 1}
					a = wave
				}
			}
			if strings.HasSuffix(name, "_carry") && n.Name == "elbow_r" {
				a = 1.08
			}
			q := mgl32.QuatRotate(a, axis)
			values = append(values, [4]float32{q.V[0], q.V[1], q.V[2], q.W})
		}
		active := false
		for _, v := range values {
			if v[3] != 1 {
				active = true
			}
		}
		if !active {
			continue
		}
		channels = append(channels, object{"sampler": len(samplers), "target": object{"node": i, "path": "rotation"}})
		samplers = append(samplers, object{"input": input, "output": c.access(values, "VEC4", len(values), 5126), "interpolation": "LINEAR"})
	}
	return object{"name": name, "channels": channels, "samplers": samplers}
}
