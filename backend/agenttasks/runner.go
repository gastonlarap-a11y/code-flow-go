package agenttasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/extradirs"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/protected"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/safego"
)

// Running a task without a console (TASK-005).
//
// A console is the right place for work the person wants to watch and steer. Most tasks on a board
// are not that: they are handed over and looked at when they are done. Here the agent runs with no
// terminal at all — one turn, in a worktree of its own, to the end — and what comes back is what a
// console cannot give: what it answered, the conversation to resume it from, and what it spent.

const (
	// turnTimeout bounds one turn, from the moment it has its slot (TASK-007): an agent still
	// working after this is one nobody is watching spend. The wait for a slot is not the turn.
	turnTimeout = 60 * time.Minute

	// EventChanged carries a task whose stored half changed without the renderer asking: a turn
	// began, ended, or left the queue.
	EventChanged = "agent-task:changed"
)

// SystemPrompt is what every unattended turn that writes is told besides its task (TASK-038):
// what to read before writing, how far the task goes, how to verify, when to stop, and the five
// headings its answer ends under — the card's result and the next step's account are that answer.
var SystemPrompt = brief("system")

// WorkspaceInstructionsHeading introduces, in what a turn is told, the text the person wrote for
// every agent of the workspace (TASK-021), so the agent can tell it from the role it was given.
const WorkspaceInstructionsHeading = "INSTRUCTIONS OF THIS WORKSPACE (written by the person, for every agent working in it):"

// ParallelNote is added to what a turn is told when other agents have turns going in the same
// repository at that moment (TASK-009).
const ParallelNote = `Other agents are working in this repository right now, each in a checkout of its own and on a branch of its own.

- Stay in the current directory: do not read, change or remove another worktree, and do not switch, merge, rebase or delete a branch that is not yours.
- A file outside your task may change under someone else's hands: do not rely on having read it, and do not "fix" what another agent left half done.
- If your task needs something that is not in your checkout yet, say so in your answer — under Not done, when you report under headings — instead of writing it yourself.`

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
	// Effort is the reasoning effort the model is asked for (TASK-034); "" is the engine's own
	// default, and one the engine does not take is dropped by it, not refused.
	Effort string
	// ReadOnly holds the turn to reading the checkout.
	ReadOnly bool
	// Schema constrains the answer to a JSON Schema, where the engine can.
	Schema string
	// Folders are the workspace's context folders the turn may reach (AGT-028). Set by the
	// runner, for every turn alike.
	Folders []extradirs.Dir
	// Protected are the workspace's protected commands (AGT-030), as patterns: refused to the
	// turn where the engine can refuse. Set by the runner, for every turn alike.
	Protected []string
	// MCPConfig is the file naming the MCP servers the turn is started with, and MCPServers their
	// names, for the engine to allow (TASK-037). Set by the runner; "" and nil is none. An engine
	// that cannot take them leaves them out.
	MCPConfig  string
	MCPServers []string
	// ReadShell lets a turn that only reads run the commands its engine counts as reading
	// (TASK-039). Set by the runner, for a reading turn in a checkout made for the task.
	ReadShell bool
	// Allowed are the rules the workspace allows its agents without asking (TASK-040). Set by the
	// runner, for every turn alike; an engine that cannot be handed them leaves them out.
	Allowed []string
	// Auto leaves what nothing allowed ahead to the engine's own classifier instead of having it
	// refused (TASK-044). Set by the runner from the workspace's choice, for a turn with a shell;
	// an engine with no classifier leaves it out.
	Auto bool
	// SkillsPlugin is the folder holding the workspace's enabled skills as the engine loads them
	// (TASK-046); "" when the workspace has none. Set by the runner, for every turn alike; an
	// engine that cannot load it leaves it out.
	SkillsPlugin string
}

// Toolbox is what a turn is handed to ask besides reading files (TASK-037): the code map of its
// checkout and, for a turn that writes, the workspace's own MCP servers.
type Toolbox struct {
	// Config is the path of the MCP configuration written for the turn; "" is no tools.
	Config string
	// Servers are the names of the servers in it.
	Servers []string
	// Map says the code map is one of them: the turn is then told what it is for.
	Map bool
}

// Outcome is what the engine answers.
type Outcome struct {
	Text      string
	SessionID string
	Provider  string
	Model     string
	// Effort is the one the engine was handed, "" when it was handed none.
	Effort string
	// Nil when the engine reported no usage.
	BilledTokens *int64
	CachedTokens *int64
	CostUSD      *float64
	// Seen is the tools the turn called and the files it read; nil when the engine named none.
	Seen *Seen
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
	// Open makes a worktree of repo, on a branch of its own from the branch `from` — where repo
	// stands, when blank — and answers the commit it was made from.
	Open(ctx context.Context, repo, name, from string) (path, branch, base string, err error)
	// Fork makes a branch of repo from where it stands, with no worktree, and answers its name.
	Fork(ctx context.Context, repo, name string) (branch string, err error)
	// Merge merges branch into target without touching any checkout, and answers the conflicted
	// paths when it could not.
	Merge(ctx context.Context, repo, branch, target string) (conflicts []string, err error)
	// MergeInto merges the branch target into the worktree at path, in that checkout, and answers
	// the conflicted paths: they are left in the tree with their markers, the merge unfinished,
	// for an agent to settle (TASK-019). Commit finishes it; Abandon undoes it.
	MergeInto(ctx context.Context, path, target string) (conflicts []string, err error)
	// Unresolved answers which of files still carry conflict markers in the worktree at path.
	Unresolved(ctx context.Context, path string, files []string) []string
	// Abandon undoes an unfinished merge in the worktree at path, back to its last commit.
	Abandon(ctx context.Context, path string) error
	// Commit records everything changed in a worktree, reporting whether anything was.
	Commit(ctx context.Context, path, message string) (bool, error)
	// Squash replaces what the worktree at path holds since the commit base by one commit of
	// paths, with message (TASK-025). What is not among paths stays in the worktree, uncommitted.
	Squash(ctx context.Context, path, base, message string, paths []string) error
	// Agent is one of the workspace's agents by its id, as a role to work as (TASK-026); false
	// when it is gone, switched off, or of another workspace.
	Agent(ctx context.Context, workspaceID, id string) (Role, bool)
	// Verify runs the project's verification command in dir; false when the project has none.
	Verify(ctx context.Context, projectID, dir string) (Check, bool)
	// Changes is what dir holds that the commit base does not, shaped for a prompt within budget
	// characters; zero is the usual budget of a prompt's diff.
	Changes(ctx context.Context, dir, base string, budget int) (string, error)
	// Measure is how much dir changed since the commit base.
	Measure(ctx context.Context, dir, base string) (Size, error)
	// Discard removes a worktree and its branch, whatever it holds.
	Discard(ctx context.Context, repo, path string) error
	// Pending is how many files the worktree at path holds that are not committed: what Discard
	// would destroy.
	Pending(ctx context.Context, path string) (int, error)
	// Role is the workspace's own agent for a role, when it has one (TASK-011).
	Role(ctx context.Context, workspaceID, role string) (Role, bool)
	// Reach is the context folders of the workspace repo belongs to, for a turn working in dir
	// (AGT-028): what the agent is told about them, and the folders. None is "" and nil.
	Reach(ctx context.Context, repo, dir string) (note string, folders []extradirs.Dir)
	// Instructions is what the person wrote for every agent of the workspace repo belongs to
	// (AGT-019), "" when there is none: a turn is told what a console of that workspace is.
	Instructions(ctx context.Context, repo string) string
	// Protected are the commands the agents of repo's workspace may not run on their own
	// (AGT-030), as patterns; none is nil.
	Protected(ctx context.Context, repo string) []string
	// Allowed are the rules the workspace repo belongs to allows its agents without asking
	// (TASK-040), as the engine reads them; none is nil.
	Allowed(ctx context.Context, repo string) []string
	// Auto reports whether the workspace repo belongs to leaves what it neither allowed nor
	// protected to the engine's classifier (TASK-044), rather than having it refused.
	Auto(ctx context.Context, repo string) bool
	// Skills stages the enabled skills of the workspace repo belongs to for a turn and answers
	// the folder that holds them (TASK-046); "" when it has none, or they could not be staged.
	Skills(ctx context.Context, repo string) string
	// Restore puts the worktree at path back to its last commit, files git does not know
	// removed (TASK-039): what undoes a turn that was only to read.
	Restore(ctx context.Context, path string) error
	// Tools writes what a turn of a task in repo may ask (TASK-037) — the code map of the checkout
	// at root and, unless the turn only reads, the MCP servers of repo's workspace — and answers
	// it with what removes it once the turn is over. Never a nil func; nothing is the empty Toolbox.
	Tools(ctx context.Context, repo, root string, readOnly bool) (Toolbox, func())
	// ContextFolder answers what folder holds uncommitted, for a context step of a task in repo
	// (TASK-020). An error says why the step may not update it, in words for the person: it is not
	// a context folder of the workspace, not one an agent may change, or not a git repository.
	ContextFolder(ctx context.Context, repo, folder string) ([]FolderFile, error)
}

// Runner starts, follows and stops the unattended turns.
type Runner struct {
	store   *Store
	engine  Engine
	place   Workplace
	emitter bridge.Emitter
	slots   *governor
	// turnLimit bounds one turn once it has its slot: turnTimeout, outside a test.
	turnLimit time.Duration
	// policy is set once by Configure, before anything is started.
	policy Policy

	mu sync.Mutex
	// stops holds, by task, the way to end what is running for it.
	stops map[string]context.CancelFunc
}

// NewRunner wires the runner.
func NewRunner(store *Store, engine Engine, place Workplace, emitter bridge.Emitter) *Runner {
	if emitter == nil {
		emitter = bridge.NopEmitter{}
	}
	runner := &Runner{
		store: store, engine: engine, place: place, emitter: emitter,
		slots: newGovernor(maxTurns, maxTurnsPerModel), turnLimit: turnTimeout,
		stops: make(map[string]context.CancelFunc, 4),
	}
	runner.Configure(Policy{})
	return runner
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
	// Effort is the reasoning effort asked for (TASK-034), blank for the engine's own default. For
	// one turn it wins over the agent's; for a pipeline it is what a step whose agent names none
	// works at, as Model is.
	Effort string `json:"effort"`
	// Pipeline runs the task through a pipeline's steps instead of one turn (TASK-009); always in
	// a worktree of its own. Blank on a task whose pipeline halted resumes it where it stopped.
	Pipeline string `json:"pipeline"`
	// Agent is the workspace's agent a single turn works as (TASK-026): its prompt, and its engine
	// and model unless Provider and Model say otherwise. Blank is nobody in particular. A
	// pipeline's steps choose their own by role, so it is not read there.
	Agent string `json:"agent"`
	// ApprovePlan starts a pipeline that stops after each plan for the person to approve it
	// (TASK-028); Approve, on a run halted for that, is the approval: it goes on at the next step.
	// Resuming with a Message instead asks for the plan to be changed.
	ApprovePlan bool `json:"approve_plan"`
	Approve     bool `json:"approve"`

	// Base is the branch the task's worktree is made from, blank for where the project stands;
	// Role is who does the work (TASK-011). Both are a team's to set (TASK-014), never the
	// renderer's: a branch name from the wire would be handed to git.
	Base string `json:"-"`
	Role string `json:"-"`
}

// Start begins a turn and answers the task as it now stands. The turn itself outlives the call.
func (r *Runner) Start(ctx context.Context, request StartRequest) (Task, error) {
	task, work, err := r.begin(ctx, request, false)
	if err != nil {
		return Task{}, err
	}
	// Work that queued no turn — a run gone on with past its last step (TASK-044) — ends at once,
	// and the call waits for it: with no new turn to tell the two apart, an answer read before it
	// ended would put the card back to waiting after the event that said it had finished.
	if !r.turnQueued(ctx, task.ID) {
		work()
		r.release(task.ID)
		return r.store.Get(ctx, task.ID)
	}
	safego.Go("agent-task-run", func() {
		defer r.release(task.ID)
		work()
	})
	return r.store.Get(ctx, task.ID)
}

// turnQueued reports whether a task that has just been begun has a turn waiting to be taken. One
// that cannot be read is taken to have one: its work is then run as any other is.
func (r *Runner) turnQueued(ctx context.Context, taskID string) bool {
	task, err := r.store.Get(ctx, taskID)
	return err != nil || (task.Run != nil && task.Run.State.live())
}

// begin makes the task this caller's and records its first turn as queued. It answers the work
// that runs it — to be called once, followed by release.
//
// attached keeps the work under ctx's cancellation, for a caller that stays for it (a team's
// scheduler); otherwise it is cut loose, because a command's context ends when the command answers.
func (r *Runner) begin(ctx context.Context, request StartRequest, attached bool) (Task, func(), error) {
	task, err := r.store.Get(ctx, request.TaskID)
	if err != nil {
		return Task{}, nil, err
	}
	if task.Pipeline == pipelineTeam {
		// Its card stands for a lead's plan and its parts, not for a turn of its own (TASK-014).
		return Task{}, nil, ErrIsTeam
	}
	// A pipeline that halted is gone on with, where it stopped, by starting the task again; so is
	// one left waiting for quota by a run of the application that has ended (TASK-016).
	// A task put back among the pending ones — a plan rejected (TASK-028) — is started, not gone on with.
	resuming := request.Pipeline == "" && task.Pipeline != "" && task.Progress != nil && task.Status != StatusPending &&
		(task.Progress.State == ProgressHalted || task.Progress.State == ProgressPaused)
	if resuming {
		request.Pipeline = task.Pipeline
	}
	var pipeline Pipeline
	if request.Pipeline != "" {
		if pipeline, err = r.store.Pipeline(ctx, task.WorkspaceID, request.Pipeline); err != nil {
			return Task{}, nil, err
		}
		// Its steps are reviewed against the commit the worktree started from, and its work is
		// committed step by step: neither belongs in the person's own checkout.
		request.Worktree = true
	}

	jobCtx, err := r.claim(ctx, task.ID, attached)
	if err != nil {
		return Task{}, nil, err
	}
	var where site
	begin := func() (func(), error) {
		var err error
		if where, err = r.locate(ctx, task, request.Worktree, request.Base); err != nil {
			return nil, err
		}
		if request.Pipeline == "" {
			run, err := r.store.BeginRun(ctx, Run{
				TaskID: task.ID, State: RunQueued, Provider: request.Provider, Model: request.Model, Effort: request.Effort,
				RepoPath: where.repo, WorkPath: where.path, Branch: where.branch, Base: where.base,
				SessionID: where.session, Prompt: singlePrompt(task, request.Message, where.session != ""),
				Message: strings.TrimSpace(request.Message),
			})
			if err != nil {
				return nil, err
			}
			// One turn leaves no pipeline behind: a task run through one before is not in one now.
			if err := r.store.SetPipeline(ctx, task.ID, "", nil); err != nil {
				return nil, err
			}
			return func() { r.work(jobCtx, task, run, request) }, nil
		}
		return r.beginPipeline(ctx, jobCtx, task, pipeline, where, request, resuming)
	}

	work, err := begin()
	if err != nil {
		r.forget(ctx, where)
		r.release(task.ID)
		return Task{}, nil, err
	}
	// A turn with no console is the task's own: whatever console it named — one opened on an
	// earlier turn's work and removed since (TASK-008) — has it no longer.
	task.Status, task.Result, task.ConsoleKey = StatusActive, "", ""
	if _, err := r.store.Save(ctx, task); err != nil {
		r.forget(ctx, where)
		r.release(task.ID)
		return Task{}, nil, err
	}
	return task, work, nil
}

// forget removes the worktree a start made for itself when that start then failed: nothing worked
// in it, and no card leads to it. A place the task already worked in is never touched.
func (r *Runner) forget(ctx context.Context, where site) {
	if !where.fresh {
		return
	}
	ctx, cancel := after(ctx, time.Minute)
	defer cancel()
	// Best effort: one left behind is still listed with the project's worktrees, to be discarded there.
	_ = r.place.Discard(ctx, where.repo, where.path)
}

// beginPipeline records a pipeline's first turn — or the one it is resumed at — and answers the
// work that runs the rest.
func (r *Runner) beginPipeline(
	ctx, jobCtx context.Context, task Task, pipeline Pipeline, where site, request StartRequest, resuming bool,
) (func(), error) {
	j := &job{
		task: task, pipeline: pipeline, site: where, request: request, started: time.Now(),
		sessions: make(map[string]string, len(pipeline.Steps)), fails: make(map[string]int, len(pipeline.Steps)),
		asks: make(map[string]int, 1), repaired: make(map[string]bool, 1), answering: -1, approvePlan: request.ApprovePlan,
		accounts: make(map[string]string, 1), demanded: make(map[string]string, 1),
		// One of a race or of a team's parts: the closing is the group's to run, once (TASK-020).
		holdClosing: task.GroupID != "",
	}
	if resuming {
		// What the run was started with outlives its halts and pauses (TASK-034): going on with
		// it names nothing — a pause ended by itself has nobody to name it — and its remaining
		// steps would otherwise fall back to the engine things are routed to and its defaults.
		j.request.Provider = firstOf(request.Provider, task.Progress.Provider)
		j.request.Model = firstOf(request.Model, task.Progress.Model)
		j.request.Effort = firstOf(request.Effort, task.Progress.Effort)
	}
	index, feedback := 0, ""
	approved := false
	// Resuming is going on in the place the pipeline worked. With that gone — the worktree merged
	// or discarded — there is nothing to go on from, and it starts over.
	if resuming && task.Run != nil && task.Run.WorkPath == where.path {
		if at := pipeline.index(task.Progress.Step); at >= 0 {
			index = at
			// How often the step has asked already outlives the halt each question is (TASK-022).
			j.asks[task.Progress.Step] = task.Progress.Asks
			// The plan stands (TASK-028): the run goes on at the step after it and after the checks
			// of it (TASK-042), which is handed the plan as on any run. Anything else said to a
			// plan that waits is a change to it.
			if next := pipeline.afterPlan(at); request.Approve && task.Progress.Awaiting == AwaitingPlan && next < len(pipeline.Steps) {
				index, approved = next, true
			}
			// A step that was refused something (TASK-044): the person goes on without it, at the
			// step after — past the last one there is none, and the run ends as that step left
			// it — or has allowed what it needed, and the step takes its turn again.
			if task.Progress.Awaiting == AwaitingRefused {
				if request.Approve {
					index, approved = at+1, true
				} else {
					j.redo = task.Progress.Step
				}
			}
		}
		// How the run was started outlives its halts: a plan changed on request waits again.
		j.approvePlan = task.Progress.ApprovePlan
		// So does what the card said of it so far — the folders its steps updated and how its last
		// review read — which a run that goes on, or ends without another turn, still has to say.
		j.updated = append(j.updated, task.Progress.Updated...)
		j.review = task.Progress.Review
		// What its steps already know is in their conversations; they belong to the folder they
		// were held in, so only the turns taken where the task works now count.
		runs, err := r.store.Runs(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		for _, past := range runs {
			if past.Step == "" || past.WorkPath != where.path {
				continue
			}
			if past.SessionID != "" {
				j.sessions[past.Step] = past.SessionID
			}
			if at := pipeline.index(past.Step); at >= 0 && past.State == RunDone {
				switch pipeline.Steps[at].Kind {
				case StepPlan:
					j.plan = past.Text
				case StepWork:
					// What a context step gone on at is told the work was (TASK-020).
					j.summary = past.Text
					j.accounts[past.Step] = past.Text
				case StepReview:
					// What that reviewer still stands on, for its next round to be reminded of (TASK-038).
					delete(j.demanded, past.Step)
					verdict, read := parseVerdict(past.Text)
					if !read {
						continue
					}
					if verdict.Verdict != "ok" {
						if required := remarks(verdict.Must); required != "" {
							j.demanded[past.Step] = required
						}
					}
					// What the last review of the change noted without requiring, for the result.
					if _, ofPlan := pipeline.checkedPlan(pipeline.Steps[at]); !ofPlan {
						j.notes = remarks(append(verdict.Should, verdict.Nit...))
					}
				default:
				}
			}
		}
		// What the person wrote on resuming is what the step is told; a work step with nothing
		// said is told to go on.
		// A step begun on an approved plan was never started: it is told what any first turn is.
		if !approved {
			feedback = strings.TrimSpace(request.Message)
			// A review is told the change or the plan and nothing else: what was written on going
			// on at one never reaches it, so it is not kept as said to it (TASK-041).
			if pipeline.Steps[index].Kind != StepReview {
				j.said = feedback
			}
			switch {
			case j.redo != "" && pipeline.Steps[index].Kind == StepWork:
				// Told why it is asked again, then what the person added (TASK-044). A context
				// step is told the same with the rest of what it is handed (contextPrompt).
				said := feedback
				if feedback = brief("step-redo"); said != "" {
					feedback += "\n\nThe person adds:\n" + said
				}
			case feedback == "" && pipeline.Steps[index].Kind == StepWork:
				feedback = "Continue with the task: " + goalOf(task)
			}
		}
	}

	// Gone on with past its last step: there is no turn to take, and the run ends as it stood.
	// Start waits for work that queued no turn, so what it answers is the task as it ended.
	if index >= j.end() {
		last := index - 1
		return func() { r.finish(jobCtx, j, pipeline.Steps[last], last) }, nil
	}

	first, halt := r.beginStep(ctx, j, pipeline.Steps[index], feedback)
	if halt != "" {
		return nil, errors.New(halt)
	}
	return func() {
		r.announce(jobCtx, task.ID)
		r.runPipeline(jobCtx, j, index, first)
	}, nil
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
// Unless attached, it is cut loose from the call's cancellation: a command's context ends when the
// command answers, and the turn has an hour to go.
func (r *Runner) claim(ctx context.Context, taskID string, attached bool) (context.Context, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, busy := r.stops[taskID]; busy {
		return nil, ErrBusy
	}
	if !attached {
		ctx = context.WithoutCancel(ctx)
	}
	ctx, cancel := context.WithCancel(ctx)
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

// locate decides where the task is worked on.
func (r *Runner) locate(ctx context.Context, task Task, worktree bool, from string) (site, error) {
	// A task that has worked somewhere goes on working there, in the same conversation — unless
	// the place is gone, which is a worktree somebody merged or discarded.
	if last := task.Run; last != nil && last.WorkPath != "" && isDir(last.WorkPath) {
		return site{repo: last.RepoPath, path: last.WorkPath, branch: last.Branch, base: last.Base, session: last.SessionID}, nil
	}

	if task.ProjectID == nil {
		return site{}, ErrNoProject
	}
	repo, err := r.place.ProjectPath(ctx, *task.ProjectID)
	if err != nil {
		return site{}, err
	}
	where := site{repo: repo, path: repo}
	if worktree {
		if where.path, where.branch, where.base, err = r.place.Open(ctx, repo, worktreeName(task.Title, time.Now()), from); err != nil {
			return site{}, err
		}
		where.fresh = true
	}
	return where, nil
}

// singlePrompt is what a task's one turn is told: its goal the first time, and afterwards what the
// person wrote, in the conversation that already knows the goal.
func singlePrompt(task Task, message string, continuing bool) string {
	message = strings.TrimSpace(message)
	switch {
	case continuing && message != "":
		return message
	case continuing:
		return "Continue with the task: " + goalOf(task)
	case message != "":
		return goalOf(task) + "\n\n" + message
	default:
		return goalOf(task)
	}
}

// work is the turn, start to finish, and what its end means for the task.
func (r *Runner) work(ctx context.Context, task Task, run Run, request StartRequest) {
	r.announce(ctx, task.ID)
	role := r.roleOf(ctx, task.WorkspaceID, request.Role)
	provider, model, effort := castAs(role, request)
	if request.Role == "" && request.Agent != "" {
		// The person's own choice of agent (TASK-026). What they chose beside it — an engine, a
		// model, an effort — is theirs too, and wins over the agent's.
		lookup, cancel := after(ctx, 10*time.Second)
		if agent, found := r.place.Agent(lookup, task.WorkspaceID, request.Agent); found {
			role = agent
			provider, model = firstOf(request.Provider, agent.Provider), firstOf(request.Model, agent.Model)
			effort = firstOf(request.Effort, agent.Effort)
		}
		cancel()
	}
	run = r.turn(ctx, run, Turn{
		Prompt: run.Prompt, SystemPrompt: withRole(SystemPrompt, role), WorkDir: run.WorkPath, SessionID: run.SessionID,
		Provider: provider, Model: model, Effort: effort,
	})

	if run.State == RunDone {
		if err := r.record(ctx, run, task.Title); err != nil {
			// The agent's work is in the worktree and on no commit. Called finished, a team would
			// merge a branch that holds none of it and remove the worktree that does. The turn's
			// answer and what it spent stay on its row; the task waits on the person, with why.
			run.State, run.Error = RunFailed, uncommitted(err)
			r.save(ctx, run)
		} else {
			// The agent's turn is over and its work is there to read: the same move a console makes
			// when its agent calls the task done (TASK-003).
			r.settle(ctx, task.ID, StatusReview, run.Text)
		}
	}
	r.announce(ctx, task.ID)
}

// turn runs one turn to its end and stores what became of it. It never fails: a turn that could
// not run is a run whose state says so.
func (r *Runner) turn(ctx context.Context, run Run, turn Turn) Run {
	model := turn.Provider + "/" + turn.Model
	if err := r.slots.acquire(ctx, model); err != nil {
		return r.close(ctx, run, Outcome{}, err)
	}
	defer r.slots.release(model)

	// The bound starts here and not before the wait: a turn queued behind others for most of an
	// hour used to fail "stopped after 1h0m0s" without its engine ever having been started.
	ctx, cancel := context.WithTimeout(ctx, r.turnLimit)
	defer cancel()

	run.State = RunRunning
	run = r.save(ctx, run)
	r.announce(ctx, run.TaskID)

	// Told only when it is true, and as it starts: an agent that reads the repository's history or
	// its other branches mid-turn would otherwise take another's half-done work for the state of
	// things. A count that cannot be read is no note — the turn is not held up for it.
	if others, err := r.store.WorkingAlongside(ctx, run.RepoPath, run.TaskID); err == nil && others > 0 && run.RepoPath != "" {
		turn.SystemPrompt = strings.TrimSpace(turn.SystemPrompt + "\n\n" + ParallelNote)
	}

	// What the person wrote for every agent of the workspace (TASK-021), which a console gets as
	// its instructions file. Every turn gets it, a context step's included: it is where "ask before
	// touching a shared environment" lives, and that holds whichever folder the turn works in.
	if run.RepoPath != "" {
		if instructions := r.place.Instructions(ctx, run.RepoPath); instructions != "" {
			turn.SystemPrompt = strings.TrimSpace(turn.SystemPrompt + "\n\n" + WorkspaceInstructionsHeading + "\n" + instructions)
		}
	}

	// The workspace's protected commands (AGT-030): refused to the turn, and said to it — so that
	// meeting the refusal it stops and names the command instead of looking for a way round.
	if run.RepoPath != "" {
		if patterns := r.place.Protected(ctx, run.RepoPath); len(patterns) > 0 {
			turn.Protected = patterns
			turn.SystemPrompt = strings.TrimSpace(turn.SystemPrompt + "\n\n" + protected.Note(patterns))
		}
	}

	// The workspace's skills, as a console of it gets them (TASK-046): how this team builds,
	// tests and names things is as true for a turn nobody attends. The engine lists them to the
	// model itself, so the turn is told nothing more here.
	if run.RepoPath != "" {
		turn.SkillsPlugin = r.place.Skills(ctx, run.RepoPath)
	}

	// A turn that only reads may run commands that only read where a stray file can be undone:
	// in a checkout made for the task, never in the person's own (TASK-039).
	undo := func() int { return 0 }
	if turn.ReadOnly && ownCheckout(run) && sameFolder(turn.WorkDir, run.WorkPath) {
		turn.ReadShell = true
		undo = r.keepPristine(ctx, run.WorkPath)
	}

	// What the workspace allows without asking (TASK-040), said to the turn for the same reason
	// the protected commands are: a step that only reads would otherwise never try the test run it
	// was allowed. A turn with no shell — a lead, a judge — has nothing to run a rule in, and
	// telling it of one would send it looking for a tool it does not have.
	if run.RepoPath != "" && (!turn.ReadOnly || turn.ReadShell) {
		if rules := r.place.Allowed(ctx, run.RepoPath); len(rules) > 0 {
			turn.Allowed = rules
			turn.SystemPrompt = strings.TrimSpace(turn.SystemPrompt + "\n\n" + protected.AllowedNote(rules))
		}
		// And what becomes of everything neither list names (TASK-044). The engine that can do
		// it is the one that tells the turn, since only it knows it is that engine.
		turn.Auto = r.place.Auto(ctx, run.RepoPath)
	}

	// The workspace's context folders, as a console gets them (AGT-028): reached and told about.
	// A turn a caller already gave folders to keeps them.
	if run.RepoPath != "" && turn.Folders == nil {
		if note, folders := r.place.Reach(ctx, run.RepoPath, turn.WorkDir); len(folders) > 0 {
			turn.Folders = folders
			turn.SystemPrompt = strings.TrimSpace(turn.SystemPrompt + "\n\n" + note)
		}
	}

	// The map of the task's checkout — also for a step that works in another folder, which is
	// there to write about that checkout — and the workspace's servers (TASK-037).
	done := r.equip(ctx, run.RepoPath, firstOf(run.WorkPath, turn.WorkDir), &turn)
	defer done()

	// The engine's process does not end with the context, on purpose; this is what ends it.
	unhook := context.AfterFunc(ctx, func() { r.engine.Stop(run.ID) })
	defer unhook()

	outcome, err := r.engine.Turn(ctx, run.ID, turn)
	// Whatever its end: a turn that failed half-way read what it read (TASK-029).
	run.Activity = summarise(outcome.Seen, turn.WorkDir, turn.Folders)
	if undone := undo(); undone > 0 {
		if run.Activity == nil {
			run.Activity = &Activity{Tools: []ToolCount{}, Reads: []ReadGroup{}, Refused: []Refused{}}
		}
		run.Activity.Undone = undone
	}
	return r.close(ctx, run, outcome, err)
}

// ownCheckout reports whether run works in a checkout made for its task rather than in the
// repository's own folder.
func ownCheckout(run Run) bool {
	return run.WorkPath != "" && !sameFolder(run.WorkPath, run.RepoPath)
}

func sameFolder(a, b string) bool {
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

// keepPristine answers what undoes the files a reading turn leaves in the worktree at path, and
// says how many there were (TASK-039). The engine's own idea of a command that only reads is not
// exact — `git log --output=<file>` was measured to write one — and a file left behind would be
// committed with the next step's work.
//
// Only a worktree that was clean to begin with is restored: what it held before the turn is
// somebody's, and is never removed on a guess.
func (r *Runner) keepPristine(ctx context.Context, path string) func() int {
	before, err := r.place.Pending(ctx, path)
	if err != nil || before > 0 {
		// A worktree that cannot be read is treated as one that held something: no guard, because
		// a restore decided without knowing what was there could remove somebody's work.
		return func() int { return 0 }
	}
	return func() int {
		// The turn's own context may be over — stopped, or out of time — and what it left is
		// still to be undone.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreLimit)
		defer cancel()
		after, err := r.place.Pending(ctx, path)
		if err != nil || after == 0 {
			return 0
		}
		if err := r.place.Restore(ctx, path); err != nil {
			return 0 // left as it is: the next step's commit shows it, which is better than a wrong count
		}
		return after
	}
}

// restoreLimit bounds the undoing of a reading turn's stray files.
const restoreLimit = 30 * time.Second

// equip hands turn what it may ask besides reading files (TASK-037), and answers what takes it
// away again when the turn is over: the code map of the checkout at root, and — for a turn that
// writes — the MCP servers of the workspace repo belongs to. A turn told about the map is told
// what it is for; one with nothing to be handed is left as it was.
func (r *Runner) equip(ctx context.Context, repo, root string, turn *Turn) func() {
	if repo == "" || root == "" {
		return func() {}
	}
	box, done := r.place.Tools(ctx, repo, root, turn.ReadOnly)
	if box.Config == "" {
		return done
	}
	turn.MCPConfig, turn.MCPServers = box.Config, box.Servers
	if box.Map {
		turn.SystemPrompt = strings.TrimSpace(turn.SystemPrompt + "\n\n" + brief("map-note"))
	}
	return done
}

// close writes a turn's end: what it answered and spent, and which of the three ends it was. ctx
// is the turn's own, read for why it ended.
func (r *Runner) close(ctx context.Context, run Run, outcome Outcome, err error) Run {
	run.Text = outcome.Text
	if outcome.SessionID != "" {
		run.SessionID = outcome.SessionID
	}
	if outcome.Provider != "" {
		// What the turn really ran on: the routed engine, and the effort that engine was handed —
		// none, when the one asked for is not one it takes.
		run.Provider, run.Model, run.Effort = outcome.Provider, outcome.Model, outcome.Effort
	}
	run.BilledTokens, run.CachedTokens, run.CostUSD = outcome.BilledTokens, outcome.CachedTokens, outcome.CostUSD

	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		run.State, run.Error = RunFailed, fmt.Sprintf("stopped after %s", r.turnLimit)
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
//
// A commit that fails is answered, never swallowed: the repository's hooks run on it and may
// refuse it, and a repository with no identity refuses every one. Everything after — a review of
// the change, a team's merge of the branch — reads the commit, not the worktree.
func (r *Runner) record(ctx context.Context, run Run, title string) error {
	if run.Branch == "" {
		return nil
	}
	ctx, cancel := after(ctx, time.Minute)
	defer cancel()
	_, err := r.place.Commit(ctx, run.WorkPath, "feat(agent): "+subject(title))
	return err
}

// uncommitted says, in words for the person, that a turn's work could not be committed.
func uncommitted(err error) string {
	return "the turn finished, but its changes could not be committed: " + err.Error() +
		" — they are in the worktree, uncommitted. Settle what refused the commit and start the task again to go on."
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
