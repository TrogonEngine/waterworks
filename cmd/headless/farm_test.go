package main

import (
	"flag"
	"testing"

	"github.com/trogonengine/trogon/headless"
)

func TestFarmFlags(t *testing.T) {
	fs := flag.NewFlagSet("headless", flag.ContinueOnError)
	farm := addFarmFlags(fs)
	if err := fs.Parse([]string{"-farm", "3"}); err != nil {
		t.Fatal(err)
	}
	var o headless.Options
	if farm(&o) || o.RunFarm == nil || o.FarmTicks == nil {
		t.Fatal("the agent host got no farm")
	}
	fs = flag.NewFlagSet("headless", flag.ContinueOnError)
	farm = addFarmFlags(fs)
	if err := fs.Parse([]string{"-farm-worker"}); err != nil {
		t.Fatal(err)
	}
	if o := (headless.Options{}); !farm(&o) || o.RunFarm != nil {
		t.Fatal("-farm-worker did not make a worker")
	}
}
