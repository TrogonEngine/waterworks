package playtest

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sync"
	"time"
)

// DefaultIdle is how long a pooled farm worker waits for its next run.
const DefaultIdle = 30 * time.Second

var errPoolClosed = errors.New("the farm's worker pool is closed")

// Pool keeps farm worker processes between runs (see [Farm.Pool]), so a
// run after the first skips the process start and the level load. A
// worker that crashed, or was cut off by a run's deadline, is never kept.
// The zero Pool is ready to use; Close ends every worker.
type Pool struct {
	// Idle is how long a worker waits for its next run before it exits;
	// 0 means DefaultIdle.
	Idle time.Duration

	mu     sync.Mutex
	ctx    context.Context // every pooled process ends with it
	cancel context.CancelFunc
	idle   map[string][]*pooled
	closed bool
}

type pooled struct {
	w *worker
	t *time.Timer
}

// base is the context pooled processes are started with.
func (p *Pool) base() context.Context {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ctx == nil {
		p.ctx, p.cancel = context.WithCancel(context.Background())
		if p.closed {
			p.cancel()
		}
	}
	return p.ctx
}

func (p *Pool) isClosed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// Len reports the workers waiting for a run.
func (p *Pool) Len() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, l := range p.idle {
		n += len(l)
	}
	return n
}

// get takes an idle worker started with key, or returns nil.
func (p *Pool) get(key string) *worker {
	p.mu.Lock()
	defer p.mu.Unlock()
	for l := p.idle[key]; len(l) > 0; {
		e := l[len(l)-1]
		l = l[:len(l)-1]
		p.idle[key] = l
		// A timer that already fired is closing its worker.
		if e.t.Stop() {
			return e.w
		}
	}
	return nil
}

// put keeps an idle worker until its next run or its expiry.
func (p *Pool) put(key string, w *worker) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		p.mu.Unlock()
		w.close() // not under p.mu: it waits for the process
		p.mu.Lock()
		return
	}
	e := &pooled{w: w}
	e.t = time.AfterFunc(cmp.Or(p.Idle, DefaultIdle), func() { p.expire(key, e) })
	if p.idle == nil {
		p.idle = map[string][]*pooled{}
	}
	p.idle[key] = append(p.idle[key], e)
}

func (p *Pool) expire(key string, e *pooled) {
	p.mu.Lock()
	if l, ok := p.idle[key]; ok {
		p.idle[key] = slices.DeleteFunc(l, func(x *pooled) bool { return x == e })
	}
	p.mu.Unlock()
	e.w.close()
}

// Close ends every worker: idle ones now, those in a run at once too,
// which fails that run. A farm with a closed pool refuses to run.
func (p *Pool) Close() error {
	p.mu.Lock()
	p.closed = true
	all := p.idle
	p.idle = nil
	if p.cancel != nil {
		p.cancel()
	}
	p.mu.Unlock()
	for _, l := range all {
		for _, e := range l {
			if e.t.Stop() {
				e.w.close()
			}
		}
	}
	return nil
}
