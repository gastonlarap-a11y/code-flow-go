package agenttasks

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TASK-007: a cap across everything and a smaller one per model; whoever is past either waits, and
// a wait ends when a slot is given back or the waiter is stopped.
func TestTheGovernorCapsTurnsOverallAndPerModel(t *testing.T) {
	slots := newGovernor(3, 2)
	ctx := t.Context()

	require.NoError(t, slots.acquire(ctx, "opus"))
	require.NoError(t, slots.acquire(ctx, "opus"))

	// A third turn on the same model waits although a slot is free overall.
	blocked, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, slots.acquire(blocked, "opus"), context.DeadlineExceeded)

	// Another model takes the last slot, and then nobody gets one.
	require.NoError(t, slots.acquire(ctx, "haiku"))
	blocked, cancel = context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, slots.acquire(blocked, "sonnet"), context.DeadlineExceeded)

	// A slot given back goes to whoever was waiting for it.
	got := make(chan error, 1)
	waiting := make(chan struct{})
	go func() {
		close(waiting)
		got <- slots.acquire(ctx, "sonnet")
	}()
	<-waiting
	slots.release("haiku")
	select {
	case err := <-got:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter never got the slot that was freed")
	}

	slots.release("opus")
	slots.release("opus")
	slots.release("sonnet")
	assert.Zero(t, slots.running)
	assert.Empty(t, slots.byModel)
}
