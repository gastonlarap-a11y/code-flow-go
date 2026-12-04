package agenttasks

import (
	"context"
	"sync"
)

// How many unattended turns run at once (TASK-007).
//
// Each is an agent with a tool loop: a process tree, a share of the machine and a share of the
// account's rate limit. Nothing stops a board from being asked for twenty at once — a pipeline, a
// race and a few tasks will do it — so the turns past the cap wait their turn instead of all
// starting and all failing on the same limit.
const (
	// maxTurns is the cap across every engine and model.
	maxTurns = 6
	// maxTurnsPerModel keeps one model from taking every slot: rate limits are per model, and a
	// race is several models by definition.
	maxTurnsPerModel = 3
)

// governor hands out the slots.
type governor struct {
	total    int
	perModel int

	mu      sync.Mutex
	running int
	byModel map[string]int
	// freed is closed, and replaced, every time a slot is given back: whoever waits wakes, looks
	// again, and waits on the new one if it lost.
	freed chan struct{}
}

func newGovernor(total, perModel int) *governor {
	return &governor{total: total, perModel: perModel, byModel: make(map[string]int, 4), freed: make(chan struct{})}
}

// acquire waits for a slot for model and takes it. It gives up when ctx ends, which is how a
// queued turn is stopped.
func (g *governor) acquire(ctx context.Context, model string) error {
	for {
		g.mu.Lock()
		if g.running < g.total && g.byModel[model] < g.perModel {
			g.running++
			g.byModel[model]++
			g.mu.Unlock()
			return nil
		}
		freed := g.freed
		g.mu.Unlock()

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-freed:
		}
	}
}

// release gives a slot back.
func (g *governor) release(model string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.running--
	if g.byModel[model]--; g.byModel[model] <= 0 {
		delete(g.byModel, model)
	}
	close(g.freed)
	g.freed = make(chan struct{})
}
