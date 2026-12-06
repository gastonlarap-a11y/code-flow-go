package terminal_test

import (
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/terminal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stuckEmitter is a renderer that stops answering: once held, every event it is handed waits
// until the test ends. The session's loop emits from itself, so it stops with it — the state a
// loop blocked on anything leaves a session in.
type stuckEmitter struct {
	held    atomic.Bool
	waiting atomic.Int32
	release chan struct{}
	once    sync.Once
}

func newStuckEmitter(t *testing.T) *stuckEmitter {
	emitter := &stuckEmitter{release: make(chan struct{})}
	t.Cleanup(func() { emitter.once.Do(func() { close(emitter.release) }) })
	return emitter
}

func (e *stuckEmitter) Emit(string, any) {
	if !e.held.Load() {
		return
	}
	e.waiting.Add(1)
	<-e.release
}

// AGT-035: closing a session, and with it the application's shutdown, returns even when the
// session's loop never ends. It waited without end once: quitting hung behind a console whose
// loop had stopped, before the database was closed.
func TestClosingReturnsEvenWhenASessionsLoopNeverEnds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a Unix PTY")
	}
	if _, err := os.Stat("/bin/zsh"); err != nil {
		t.Skip("/bin/zsh is not installed here")
	}
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ZDOTDIR", "")

	emitter := newStuckEmitter(t)
	registry := terminal.NewRegistry(emitter)

	first, err := registry.OpenWith(t.Context(), terminal.Options{Cwd: t.TempDir()})
	require.NoError(t, err)
	second, err := registry.OpenWith(t.Context(), terminal.Options{Cwd: t.TempDir()})
	require.NoError(t, err)

	// Both loops stop inside an event: the renderer no longer answers, and each session prints.
	emitter.held.Store(true)
	require.NoError(t, registry.Write(first, "echo one\n"))
	require.NoError(t, registry.Write(second, "echo two\n"))
	require.True(t, waitFor(t, 10*time.Second, func() bool { return emitter.waiting.Load() >= 2 }), "both loops must be stuck")

	closed := make(chan struct{})
	started := time.Now()
	go func() {
		defer close(closed)
		registry.CloseAll()
	}()

	select {
	case <-closed:
	case <-time.After(15 * time.Second):
		t.Fatal("CloseAll never returned: a session that will not end held the shutdown")
	}
	// Two graces of two seconds, for all the sessions at once and not one after the other.
	assert.Less(t, time.Since(started), 7*time.Second)
	assert.Empty(t, registry.List(), "a session that would not end is forgotten")
}
