package main

import (
	"bytes"
	"encoding/json"
	"io"
	"testing"

	"github.com/trogonengine/waterworks/cmd/internal/traversal"
)

func TestReport(t *testing.T) {
	for _, details := range []bool{false, true} {
		args := []string{"-min", "39", "-max", "39"}
		if details {
			args = append(args, "-details")
		}
		var out bytes.Buffer
		if err := run(t.Context(), args, &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Summary string `json:"summary"`
			traversal.Result
		}
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Summary != got.Result.Summary() || got.PassingRanges == nil || len(got.PassingRanges) != 0 || len(got.Routes) != 3 || got.Runs != 6 {
			t.Fatal(out.String())
		}
		for _, route := range got.Routes {
			if details != (len(route.Samples) == 1) {
				t.Fatal(route.Name, route.Samples)
			}
		}
	}
}

func TestBadInput(t *testing.T) {
	for _, args := range [][]string{{"-min", "56"}, {"-unknown"}, {"extra"}} {
		var out bytes.Buffer
		if err := run(t.Context(), args, &out, io.Discard); err == nil || out.Len() != 0 {
			t.Fatal(args, err, out.String())
		}
	}
}
