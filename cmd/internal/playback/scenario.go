//go:build dev

package playback

import (
	"errors"
	"fmt"
	"os"

	"github.com/trogonengine/waterworks/game/autopilot"
	"github.com/trogonengine/waterworks/game/session"
	"github.com/trogonengine/waterworks/game/settings"
)

// Scenario drives the same session and recorder as the windowed client.
func Scenario(path, record string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc, err := autopilot.Parse(f)
	if err != nil {
		return err
	}
	s, err := session.NewStreaming(sc.Seed, settings.Defaults("en"))
	if err != nil {
		return err
	}
	defer s.Close()
	pilot := autopilot.Offline(s, s.Step)
	if record != "" {
		out, err := os.OpenFile(record, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		r, err := s.Record(out)
		if err != nil {
			return errors.Join(err, out.Close())
		}
		pilot = autopilot.Offline(s, r.Step)
		err = pilot.Run(sc, false)
		if err = errors.Join(err, r.Close(), out.Close()); err != nil {
			return err
		}
	} else if err := pilot.Run(sc, false); err != nil {
		return err
	}
	fmt.Printf("%s ticks=%d hash=%016x\n", sc.Name, s.Tick(), s.Hash())
	return nil
}
