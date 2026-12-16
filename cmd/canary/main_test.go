package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The test binary stands in for the programs: it prints the line named by
// the variable, as the dev builds do with -scenario.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "stand-in" {
		fmt.Println("log line")
		fmt.Println(os.Args[2])
		if os.Args[2] == "crash" {
			os.Exit(2)
		}
		return
	}
	os.Exit(m.Run())
}

func TestAgree(t *testing.T) {
	const good = "refgame.x ticks=10 hash=00000000000000aa"
	file := filepath.Join(t.TempDir(), "x.json")
	for _, tc := range []struct {
		last, want string
	}{
		{good, ""},
		{"refgame.x ticks=10 hash=00000000000000ab", "different states"},
		{"refgame.x ticks=11 hash=00000000000000aa", "different states"},
		{"nothing", "printed no hash"},
		{"crash", "exit status 2"},
	} {
		var players []player
		for i, line := range []string{good, good, tc.last} {
			players = append(players, player{fmt.Sprint("run ", i), []string{os.Args[0], "stand-in", line}})
		}
		got, err := agree(t.Context(), players, file)
		if tc.want == "" && (err != nil || got != good) || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Errorf("%q: %q, %v", tc.last, got, err)
		}
	}
	if _, err := agree(t.Context(), []player{{"missing", []string{filepath.Join(t.TempDir(), "none")}}}, file); err == nil {
		t.Error("a program that does not start passed")
	}
	if err := run(t.Context(), []string{"-scenarios", filepath.Join(t.TempDir(), "*.json")}, os.Stdout); err == nil {
		t.Error("an empty set of scenarios passed")
	}
}
