//go:build !linux

package session

import (
	"context"
	"errors"
)

// watchLogind has no equivalent outside Linux yet (M7.9).
func (*Plugin) watchLogind(context.Context) error { return errors.ErrUnsupported }
