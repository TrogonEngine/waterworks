package main

import (
	"context"
	"log/slog"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/waterworks/game/session"
)

type roomResult struct {
	room *session.PreparedRoom
	err  error
}

type roomLoader struct {
	group   *core.TaskGroup
	request session.RoomRequest
	waiting <-chan roomResult
	ready   session.Command
}

// Only Update crosses the worker boundary. FixedUpdate consumes the
// latched command alongside the player's next uncaptured action frame.
func (l *roomLoader) update(s *session.Session) {
	request, ok := s.PendingRoom()
	if !ok {
		l.request = session.RoomRequest{}
		l.waiting = nil
		l.ready = session.None
		return
	}
	if !l.request.Same(request) {
		l.request = request
		l.ready = session.None
		result := make(chan roomResult, 1)
		l.waiting = result
		if err := l.group.Go("sluice.scene", func(ctx context.Context) error {
			if ctx.Err() != nil {
				return nil
			}
			room, err := request.Prepare()
			result <- roomResult{room, err}
			return nil
		}); err != nil {
			result <- roomResult{err: err}
		}
	}
	select {
	case result := <-l.waiting:
		l.waiting = nil
		err := result.err
		if err == nil {
			err = s.StageRoom(result.room)
		}
		if err != nil {
			slog.Error("room load failed", "scene", "sluice.scene", "error", err)
			l.ready = session.FailSluice
		} else {
			l.ready = session.ActivateSluice
		}
	default:
	}
}

func (l *roomLoader) take(s *session.Session) session.Command {
	if l.ready == session.None {
		return session.None
	}
	next := l.ready
	l.ready = session.None
	if req, ok := s.PendingRoom(); ok && req.Same(l.request) {
		return next
	}
	return session.None
}
