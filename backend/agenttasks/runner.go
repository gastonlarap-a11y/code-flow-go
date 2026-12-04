package agenttasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/safego"
)

// Running a task without a console (TASK-005).
//
// A console is the right place for work the person wants to watch and steer. Most tasks on a board
// are not that: they are handed over and looked at when they are done. Here the agent runs with no
// terminal at all — one turn, in a worktree of its own, to the end — and what comes back is what a
// console cannot give: what it answered, the conversation to resume it from, and what it spent.

const (
	// turnTimeout bounds one turn. An agent still working after this is one nobody is watching
	// spend.
	turnTimeout = 60 * time.Minute

	// EventChanged carries a task whose stored half changed without the renderer asking: a turn
	// began, ended, or left the queue.
	EventChanged = "agent-task:changed"
)

// SystemPrompt is what every unattended turn is told besides its task.
const SystemPrompt = `You are working on a task unattended, in the current directory, which is a git checkout made for it. Nobody is watching and nobody can answer a question: decide, and say what you decided.

- Do the task and nothing beside it. Follow the repository's own instructions (AGENTS.md, CLAUDE.md) and its existing style.
- Verify your work with the project's own commands before you finish. Fix the code, not the check: never delete, skip or weaken a test to make it pass.
- Do not commit, push, or change branches: your changes are recorded for you when the turn ends.
- End with a short summary: what you changed, how you verified it, and anything left undone or uncertain.`

var (
	// ErrBusy refuses a second turn while the task's last one is still going.
	ErrBusy = errors.New("this task is already running")
	// ErrNoProject refuses a task whose project is gone: there is no folder to work in.
	ErrNoProject = errors.New("this task has no project to work in")
)

// Turn is what the engine is asked for one turn.
type Turn struct {
	Prompt       string
	SystemPrompt string
	WorkDir      string
	SessionID    string
	Provider     string
	Model        string
	// ReadOnly holds the turn to reading the checkout.
	ReadOnly bool
	// Schema constrains the answer to a JSON Schema, where the engine can.
	Schema string
}

// Outcome is what the engine answers.
type Outcome struct {
	Text      string
	SessionID string
	Provider  string
	Model     string
	// Nil when the engine reported no usage.
	BilledTokens *int64
	CachedTokens *int64
	CostUSD      *float64
}

// Engine runs one turn and waits for it. Declared here, at the consumer: this package knows a turn
// goes in and an answer comes out, and nothing of CLIs.
type Engine interface {
	Turn(ctx context.Context, runID string, turn Turn) (Outcome, error)
	// Stop ends the turn known by runID. Cancelling the context is not enough: the engine's
	// process is deliberately not tied to it.
	Stop(runID string)
}

// Workplace is where a task is worked on.
type Workplace interface {
	// ProjectPath is the project's folder.
	ProjectPath(ctx context.Context, projectID string) (string, error)
	// Open makes a worktree of repo, on a branch of its own from where repo stands.
	Open(ctx context.Context, repo, name string) (path, branch string, err error)
	// Commit records everything changed in a worktree, reporting whether anything was.
	Commit(ctx context.Context, path, message string) (bool, error)
}

// Runner starts, follows and stops the unattended turns.
type Runner struct {
	store   *Store
	engine  Engine
	place   Workplace
	emitter bridge.Emitter
	slots   *governor

	mu sync.Mutex
	// stops holds, by task, the way to end what is running for it.
	stops map[string]context.CancelFunc
}

// NewRunner wires the runner.
func NewRunner(store *Store, engine Engine, place Workplace, emitter bridge.Emitter) *Runner {
	if emitter == nil {
		emitter = bridge.NopEmitter{}
	}
	return &Runner{
		store: store, engine: engine, place: place, emitter: emitter,
		slots: newGovernor(maxTurns, maxTurnsPerModel),
		stops: make(map[string]context.CancelFunc, 4),
	}
}

// StartRequest is one turn asked for a task.
type StartRequest struct {
	TaskID string `json:"task_id"`
	// Worktree gives the task a worktree of its own. It only matters on the first turn: the ones
	// after it continue where that one worked.
	Worktree bool `json:"worktree"`
	// Message is what to tell the agent on a turn after the first; the first one is the goal.
	Message string `json:"message"`
	// Provider and Model override the routed engine; blank means as routed.
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// Start begins a turn and answers the task as it now stands. The turn itself outlives the call.
func (r *Runner) Start(ctx context.Context, request StartRequest) (Task, error) {
	task, err := r.store.Get(ctx, request.TaskID)
	if err != nil {
		return Task{}, err
	}
	jobCtx, err := r.claim(ctx, task.ID)
	if err != nil {
		return Task{}, err
	}

	run, err := r.prepare(ctx, task, request)
	if err != nil {
		r.release(task.ID)
		return Task{}, err
	}
	task.Status, task.Result = StatusActive, ""
	if _, err := r.store.Save(ctx, task); err != nil {
		r.release(task.ID)
		return Task{}, err
	}

	safego.Go("agent-task-run", func() {
		defer r.release(task.ID)
		r.work(jobCtx, task, run, request)
	})
	return r.store.Get(ctx, task.ID)
}

// Stop ends what is running for a task, reporting whether anything was.
func (r *Runner) Stop(taskID string) bool {
	r.mu.Lock()
	stop, found := r.stops[taskID]
	r.mu.Unlock()
	if found {
		stop()
	}
	return found
}

// claim makes the task this caller's to run, with the context its work lives under.
//
// Cut loose from the call's cancellation: a command's context ends when the command answers, and
// the turn has an hour to go.
func (r *Runner) claim(ctx context.Context, taskID string) (context.Context, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, busy := r.stops[taskID]; busy {
		return nil, ErrBusy
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.stops[taskID] = cancel
	return ctx, nil
}

func (r *Runner) release(taskID string) {
	r.mu.Lock()
	stop, found := r.stops[taskID]
	delete(r.stops, taskID)
	r.mu.Unlock()
	if found {
		stop() // frees the context; the work it carried is over
	}
}

// prepare decides where the turn works and what it is told, and records it as queued.
func (r *Runner) prepare(ctx context.Context, task Task, request StartRequest) (Run, error) {
	run := Run{TaskID: task.ID, State: RunQueued, Provider: request.Provider, Model: request.Model}

	// A task that has worked somewhere goes on working there, in the same conversation — unless
	// the place is gone, which is a worktree somebody merged or discarded.
	if last := task.Run; last != nil && last.WorkPath != "" && isDir(last.WorkPath) {
		run.RepoPath, run.WorkPath, run.Branch, run.SessionID = last.RepoPath, last.WorkPath, last.Branch, last.SessionID
		run.Prompt = strings.TrimSpace(request.Message)
		if run.Prompt == "" {
			run.Prompt = "Continue with the task: " + goalOf(task)
		}
		return r.store.BeginRun(ctx, run)
	}

	if task.ProjectID == nil {
		return Run{}, ErrNoProject
	}
	repo, err := r.place.ProjectPath(ctx, *task.ProjectID)
	if err != nil {
		return Run{}, err
	}
	run.RepoPath, run.WorkPath = repo, repo
	if request.Worktree {
		if run.WorkPath, run.Branch, err = r.place.Open(ctx, repo, worktreeName(task.Title, time.Now())); err != nil {
			return Run{}, err
		}
	}
	run.Prompt = goalOf(task)
	if message := strings.TrimSpace(request.Message); message != "" {
		run.Prompt += "\n\n" + message
	}
	return r.store.BeginRun(ctx, run)
}

// work is the turn, start to finish, and what its end means for the task.
func (r *Runner) work(ctx context.Context, task Task, run Run, request StartRequest) {
	r.announce(ctx, task.ID)
	run = r.turn(ctx, run, Turn{
		Prompt: run.Prompt, SystemPrompt: SystemPrompt, WorkDir: run.WorkPath, SessionID: run.SessionID,
		Provider: request.Provider, Model: request.Model,
	})

	if run.State == RunDone {
		r.record(ctx, run, task.Title)
		// The agent's turn is over and its work is there to read: the same move a console makes
		// when its agent calls the task done (TASK-003).
		r.settle(ctx, task.ID, StatusReview, run.Text)
	}
	r.announce(ctx, task.ID)
}

// turn runs one turn to its end and stores what became of it. It never fails: a turn that could
// not run is a run whose state says so.
func (r *Runner) turn(ctx context.Context, run Run, turn Turn) Run {
	ctx, cancel := context.WithTimeout(ctx, turnTimeout)
	defer cancel()

	model := turn.Provider + "/" + turn.Model
	if err := r.slots.acquire(ctx, model); err != nil {
		return r.close(ctx, run, Outcome{}, err)
	}
	defer r.slots.release(model)

	run.State = RunRunning
	run = r.save(ctx, run)
	r.announce(ctx, run.TaskID)

	// The engine's process does not end with the context, on purpose; this is what ends it.
	unhook := context.AfterFunc(ctx, func() { r.engine.Stop(run.ID) })
	defer unhook()

	outcome, err := r.engine.Turn(ctx, run.ID, turn)
	return r.close(ctx, run, outcome, err)
}

// close writes a turn's end: what it answered and spent, and which of the three ends it was. ctx
// is the turn's own, read for why it ended.
func (r *Runner) close(ctx context.Context, run Run, outcome Outcome, err error) Run {
	run.Text = outcome.Text
	if outcome.SessionID != "" {
		run.SessionID = outcome.SessionID
	}
	if outcome.Provider != "" {
		run.Provider, run.Model = outcome.Provider, outcome.Model
	}
	run.BilledTokens, run.CachedTokens, run.CostUSD = outcome.BilledTokens, outcome.CachedTokens, outcome.CostUSD

	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		run.State, run.Error = RunFailed, fmt.Sprintf("stopped after %s", turnTimeout)
	case ctx.Err() != nil:
		run.State, run.Error = RunStopped, ""
	case err != nil:
		run.State, run.Error = RunFailed, err.Error()
	default:
		run.State = RunDone
	}
	return r.save(ctx, run)
}

// after is a context for what must happen once a turn is over — writing its end, committing,
// telling the renderer — whether the turn's own context was stopped or not.
func after(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), limit)
}

// save stores a run from a goroutine that has nobody to report a failure to. A row that cannot be
// written — the task was deleted under its turn — leaves the run as it is in memory, which is all
// the rest of the turn needs.
func (r *Runner) save(ctx context.Context, run Run) Run {
	ctx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	if stored, err := r.store.UpdateRun(ctx, run); err == nil {
		return stored
	}
	return run
}

// record commits what a turn changed in its worktree. In the project's own folder nothing is
// committed: that checkout is the person's, and so is the decision.
func (r *Runner) record(ctx context.Context, run Run, title string) {
	if run.Branch == "" {
		return
	}
	ctx, cancel := after(ctx, time.Minute)
	defer cancel()
	// Best effort: uncommitted work is still in the worktree, where the dialog shows it.
	_, _ = r.place.Commit(ctx, run.WorkPath, "feat(agent): "+subject(title))
}

// settle moves a task on the board on the agent's behalf.
func (r *Runner) settle(ctx context.Context, taskID string, status Status, result string) {
	ctx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	task, err := r.store.Get(ctx, taskID)
	if err != nil || task.Status == StatusDone {
		// Gone, or closed by the person while the agent worked: their word stands.
		return
	}
	task.Status, task.Result = status, result
	_, _ = r.store.Save(ctx, task) // a card left in its column is found there; nothing to tell
}

// announce tells the renderer the task changed.
func (r *Runner) announce(ctx context.Context, taskID string) {
	ctx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	if task, err := r.store.Get(ctx, taskID); err == nil {
		r.emitter.Emit(EventChanged, task)
	}
}

func goalOf(task Task) string {
	if task.Goal != "" {
		return task.Goal
	}
	return task.Title
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// worktreeName is `task-<title>-<time>`: readable in the worktree list, unique per start, and
// within what a worktree may be called (63 characters, no slashes).
func worktreeName(title string, now time.Time) string {
	stamp := strconv.FormatInt(now.UnixMilli(), 36)
	slug := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(title), "-"), "-.")
	if room := 63 - len("task--") - len(stamp); len(slug) > room {
		slug = strings.TrimRight(slug[:room], "-.")
	}
	if slug == "" {
		return "task-" + stamp
	}
	return "task-" + slug + "-" + stamp
}

// subject keeps a commit subject to one short line.
func subject(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	if runes := []rune(title); len(runes) > 60 {
		title = string(runes[:60])
	}
	return title
}
