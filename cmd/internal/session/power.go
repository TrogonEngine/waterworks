package session

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// maxSupplies bounds the power supplies one reading looks at.
const maxSupplies = 64

// watchPower reads the power state until ctx ends. The kernel may ask the
// battery's controller on each read, which can take milliseconds, so it
// never runs on the frame.
func (p *Plugin) watchPower(ctx context.Context) error {
	if _, err := os.Stat(p.cfg.PowerSupply); err != nil {
		return nil
	}
	t := time.NewTicker(p.cfg.PowerPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if b := onBattery(p.cfg.PowerSupply); p.battery.Swap(b) != b {
				p.log.Info("session: power source changed", "battery", b)
			}
		}
	}
}

// onBattery reports whether a battery of the computer itself is discharging
// and no external supply is online. The batteries of mice, pads and other
// peripherals have scope "Device" and do not count.
func onBattery(dir string) bool {
	d, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer d.Close()
	names, _ := d.Readdirnames(maxSupplies)
	discharging := false
	for _, n := range names {
		attr := func(a string) string { return readAttr(filepath.Join(dir, n, a)) }
		if attr("scope") == "Device" {
			continue
		}
		switch attr("type") {
		case "Battery":
			discharging = discharging || attr("status") == "Discharging"
		case "Mains", "USB", "Wireless":
			if attr("online") == "1" {
				return false
			}
		}
	}
	return discharging
}

func readAttr(name string) string {
	f, err := os.Open(name)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 64))
	return strings.TrimSpace(string(b))
}
