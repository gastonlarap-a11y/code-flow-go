package ai

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/proc"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/safego"
)

// The process an ACP turn talks to (AI-063): started for the turn, ended with it.

// acpExitGrace is how long the agent is given to exit once its stdin is closed before its tree is
// killed. An agent holds no state worth more than that: the session is on its disk already.
const acpExitGrace = 3 * time.Second

// acpArgs is how each provider's CLI is started as an ACP agent.
var acpArgs = map[string][]string{
	"opencode": {"acp"},
}

// SpeaksACP reports whether a provider's CLI can be driven over the protocol.
func SpeaksACP(provider string) bool {
	_, speaks := acpArgs[provider]
	return speaks
}

// endSignal is a reader that says when it has nothing more to give.
type endSignal struct {
	io.Reader
	ended chan struct{}
	once  sync.Once
}

func (e *endSignal) Read(p []byte) (int, error) {
	n, err := e.Reader.Read(p)
	if err != nil {
		e.once.Do(func() { close(e.ended) })
	}
	return n, err
}

// ExecuteACP runs one turn of an agent started as `binary args…` and waits for it.
func (r Runner) ExecuteACP(ctx context.Context, run *Run, binary string, args []string, inv Invocation) (Result, error) {
	// The protocol refuses a relative working directory.
	if dir, err := filepath.Abs(inv.WorkingDir); err == nil {
		inv.WorkingDir = dir
	}

	cmd := proc.Command(context.WithoutCancel(ctx), ResolveBinary(binary, SearchDirs()), args...)
	cmd.Dir = inv.WorkingDir
	// No credential: proc.Environment cannot add one (SEC-007).
	cmd.Env = proc.Environment(SearchDirs())

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return Result{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("%s could not be started: %w", binary, err)
	}

	var (
		reads    sync.WaitGroup
		errBytes []byte
	)
	reads.Add(1)
	safego.Go("ai-acp-stderr", func() {
		defer reads.Done()
		errBytes = pump(stderr, run, StreamStderr)
	})

	output := &endSignal{Reader: stdout, ended: make(chan struct{})}
	conn := acpIO{To: stdin, From: output}
	if run != nil {
		conn.Stop = run.Stopped()
		conn.Touch = run.Touch
		conn.Line = func(line string) { run.EmitLine(StreamStdout, line) }
		safego.Go("ai-silence", run.WatchSilence)
	}

	result, turnErr := runACPTurn(conn, inv)

	// Closing stdin is how an agent is told the client is done. One that does not take the hint
	// is killed with its tree — it spawns node, which spawns more — and so is one that was
	// stopped: nothing of a stopped turn should keep running, or billing.
	_ = stdin.Close()
	exited := make(chan struct{})
	safego.Go("ai-acp-exit", func() {
		grace := time.NewTimer(acpExitGrace)
		defer grace.Stop()
		select {
		case <-exited:
		case <-grace.C:
			_ = cmd.KillTree()
		}
	})
	if errors.Is(turnErr, errACPStopped) {
		_ = cmd.KillTree()
	}

	// Every read finishes before `Wait`, for the reason the subprocess runner spells out: `Wait`
	// closes the pipes under a reader still in flight. The connection's reader ends when the
	// agent's stdout does, which is when the process — closed or killed just above — is gone.
	reads.Wait()
	<-output.ended
	_ = cmd.Wait() // the exit status says nothing the turn's own outcome has not
	close(exited)

	if run != nil {
		result.Trace = run.Trace()
		// Why it stopped beats what the stopped agent managed to say.
		if reason := run.StopReason(); reason != "" {
			return result, errors.New(reason)
		}
	}
	if turnErr == nil {
		return result, nil
	}

	// A turn that failed with nothing to show for it borrows the agent's own words, which is
	// where a CLI says its login expired or its provider refused.
	said := strings.TrimSpace(stripANSI(proc.DecodeLossyUTF8(errBytes)))
	if said != "" && (errors.Is(turnErr, errACPClosed) || errors.Is(turnErr, errACPSilent)) {
		return result, errors.New(Classify(said, false))
	}
	return result, turnErr
}
