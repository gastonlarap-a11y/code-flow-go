package agenttasks

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A pipeline is a task done in steps (TASK-009): plan it, write it, have someone else read it —
// each step an unattended turn of its own, in the task's one worktree, with a rule for what
// happens when the step does not pass.
//
// One model for everything that chains turns. A step either writes (`work`), only reads and
// answers in prose (`plan`), or only reads and answers with a verdict (`review`); a step that does
// not pass sends the work back to a step that writes, with the reason, a bounded number of times.

// StepKind is what a step's turn may do.
type StepKind string

// The three kinds.
const (
	// StepWork writes: the turn edits the checkout, and what it changed is committed.
	StepWork StepKind = "work"
	// StepPlan reads and answers in prose; its answer is handed to the steps after it.
	StepPlan StepKind = "plan"
	// StepReview reads and answers with a verdict; "fix" sends the work back. What it reads is the
	// change, or — when the step it sends back to is a plan — that plan, before anything is built on
	// it (TASK-042).
	StepReview StepKind = "review"
	// StepContext updates a context folder of the workspace after the work (TASK-020): the turn
	// runs in that folder, may read the task's checkout, and leaves what it changed uncommitted.
	StepContext StepKind = "context"
)

// Step is one turn of a pipeline.
type Step struct {
	ID   string   `json:"id"`
	Kind StepKind `json:"kind"`
	// Role names who does it (TASK-011): one of the built-in roles, or a workspace agent's.
	Role string `json:"role"`
	// Check runs the project's verification command after a work step; failing it is not passing.
	Check bool `json:"check"`
	// OnFail is the step the work goes back to when this one does not pass; "" is this very step.
	OnFail string `json:"on_fail"`
	// Retries is how many times this step may fail before the pipeline stops and asks the person.
	Retries int `json:"retries"`
	// Folder belongs to a context step alone (TASK-020): the context folder it updates, by its path.
	// Blank on every other kind.
	Folder string `json:"folder"`
	// Prompt is the step's own instruction. A context step's is what the person asks to be done in
	// its folder, and it needs one. A plan step's says what to answer with **instead of** an
	// implementation plan — a diagnosis, a report — and a work step's is told **after** the task
	// and the plan (TASK-035); both may be blank, which is the step as it always was. A review
	// step takes none: what a verdict is does not change.
	Prompt string `json:"prompt"`
	// Ask lets the step stop the pipeline to ask the person instead of deciding by itself
	// (TASK-022); ObjectTo names an earlier step whose answer it may object to, with evidence
	// (TASK-023). Both belong to a plan or a work step, and both are off unless the pipeline says so.
	Ask      bool   `json:"ask"`
	ObjectTo string `json:"object_to"`
}

// FolderFile is one file a context step left changed in its folder.
type FolderFile struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// FolderUpdate is what a context step left uncommitted in the folder it updated (TASK-020).
type FolderUpdate struct {
	Step   string       `json:"step"`
	Folder string       `json:"folder"`
	Files  []FolderFile `json:"files"`
	// Summary is the step's own account of what it did there.
	Summary string `json:"summary"`
}

// account is the update as the card's result says it: the folder, each file with its lines, and
// that none of it is committed.
func (u FolderUpdate) account() string {
	if len(u.Files) == 0 {
		return fmt.Sprintf("Context folder %s: nothing was changed.", u.Folder)
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Context folder %s — %d file(s) changed, NOT committed:\n", u.Folder, len(u.Files))
	for _, file := range u.Files {
		fmt.Fprintf(&out, "- %s (+%d −%d)\n", file.Path, file.Added, file.Removed)
	}
	return strings.TrimRight(out.String(), "\n")
}

// Pipeline is an ordered list of steps and the bounds they run within.
type Pipeline struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Steps []Step `json:"steps"`
	// MaxMinutes and MaxUSD bound one run of the pipeline; zero is no bound of that kind.
	MaxMinutes int     `json:"max_minutes"`
	MaxUSD     float64 `json:"max_usd"`
	// Builtin marks the ones that are code: they can be run and duplicated, not changed (TASK-017).
	Builtin bool `json:"builtin"`
}

const (
	// maxSteps bounds a pipeline's length.
	maxSteps = 16
	// maxRetries bounds how often one step may fail; maxPipelineMinutes how long one run may be
	// allowed. Both are what a person may type, not what makes sense: maxDispatches bounds the turns.
	maxRetries         = 8
	maxPipelineMinutes = 24 * 60
	// maxDispatches bounds how many turns one run of a pipeline may start, whatever its steps'
	// own retries add up to. Each is an agent's whole turn — a dollar or more on a large model,
	// measured — so the bound is small.
	maxDispatches = 32
	// maxStepPrompt bounds a plan or a work step's own instruction, in bytes: a few paragraphs
	// about one step, not a second system prompt.
	maxStepPrompt = 4000
)

// PlanThenImplement is the built-in pipeline of a plan and the work that follows it.
const PlanThenImplement = "plan-implement"

// Pipelines are the built-in ones.
func Pipelines() []Pipeline {
	return []Pipeline{
		{
			ID: "plan-implement-review", Name: "Plan → implement → review", MaxMinutes: 180, Builtin: true,
			Steps: []Step{
				{ID: "plan", Kind: StepPlan, Role: "architect"},
				{ID: "implement", Kind: StepWork, Role: "developer", Check: true, Retries: 2},
				{ID: "review", Kind: StepReview, Role: "reviewer", OnFail: "implement", Retries: 3},
			},
		},
		{
			// What one turn becomes when its plan is to be approved first (TASK-028).
			ID: PlanThenImplement, Name: "Plan → implement", MaxMinutes: 120, Builtin: true,
			Steps: []Step{
				{ID: "plan", Kind: StepPlan, Role: "architect"},
				{ID: "implement", Kind: StepWork, Role: "developer", Check: true, Retries: 2},
			},
		},
		{
			ID: "implement-verify-repair", Name: "Implement → verify → repair", MaxMinutes: 120, Builtin: true,
			Steps: []Step{
				{ID: "implement", Kind: StepWork, Role: "developer", Check: true, Retries: 3},
			},
		},
		// The four below came with TASK-035: the shapes work most often takes, ready to run. Each
		// step that is not a plain plan, work or review says what it is for in a prompt of its own.
		{
			// Reads and answers; changes nothing. Its report is the task's result.
			ID: "investigate", Name: "Investigate → report", MaxMinutes: 60, Builtin: true,
			Steps: []Step{
				{ID: "report", Kind: StepPlan, Role: "architect", Prompt: brief("step-report")},
			},
		},
		{
			// The cause first, by someone who only reads; then the fix, which may object to the
			// diagnosis with evidence instead of fixing what it does not believe (TASK-023).
			ID: "fix-bug", Name: "Diagnose → fix → review", MaxMinutes: 180, Builtin: true,
			Steps: []Step{
				{ID: "diagnose", Kind: StepPlan, Role: "qa", Prompt: brief("step-diagnose")},
				{ID: "fix", Kind: StepWork, Role: "developer", Check: true, Retries: 2, ObjectTo: "diagnose", Prompt: brief("step-fix")},
				{ID: "review", Kind: StepReview, Role: "reviewer", OnFail: "fix", Retries: 3},
			},
		},
		{
			// The tests are somebody else's turn: whoever wrote the change tests what they thought of.
			ID: "implement-test-review", Name: "Implement → test → review", MaxMinutes: 180, Builtin: true,
			Steps: []Step{
				{ID: "implement", Kind: StepWork, Role: "developer", Check: true, Retries: 2},
				{ID: "test", Kind: StepWork, Role: "qa", Check: true, Retries: 2, Prompt: brief("step-test")},
				{ID: "review", Kind: StepReview, Role: "reviewer", OnFail: "implement", Retries: 3},
			},
		},
		{
			// For a change that must not be wrong: read twice, the second time for what an attacker
			// controls. Either reading sends the work back to the step that writes.
			ID: "plan-implement-double-review", Name: "Plan → implement → review → security review", MaxMinutes: 240, Builtin: true,
			Steps: []Step{
				{ID: "plan", Kind: StepPlan, Role: "architect"},
				{ID: "implement", Kind: StepWork, Role: "developer", Check: true, Retries: 2},
				{ID: "review", Kind: StepReview, Role: "reviewer", OnFail: "implement", Retries: 3},
				{ID: "security", Kind: StepReview, Role: "security", OnFail: "implement", Retries: 2},
			},
		},
	}
}

// ErrUnknownPipeline is returned when a start names a pipeline there is not.
var ErrUnknownPipeline = errors.New("unknown pipeline")

// validate refuses a pipeline that could not run: no steps or too many, a step id used twice, a
// kind there is not, bounds out of range, or work sent back to a step that does not exist, or that
// neither writes nor is the plan a review checks.
func (p Pipeline) validate() error {
	if len(p.Steps) == 0 || len(p.Steps) > maxSteps {
		return fmt.Errorf("pipeline %q needs between 1 and %d steps", p.label(), maxSteps)
	}
	if p.MaxMinutes < 0 || p.MaxMinutes > maxPipelineMinutes {
		return fmt.Errorf("pipeline %q: its minutes are between 0 and %d", p.label(), maxPipelineMinutes)
	}
	if p.MaxUSD < 0 {
		return fmt.Errorf("pipeline %q: its budget cannot be negative", p.label())
	}
	kinds := make(map[string]StepKind, len(p.Steps))
	for _, step := range p.Steps {
		if step.ID == "" {
			return fmt.Errorf("pipeline %q has a step with no id", p.label())
		}
		if _, twice := kinds[step.ID]; twice {
			return fmt.Errorf("pipeline %q names step %q twice", p.label(), step.ID)
		}
		switch step.Kind {
		case StepWork, StepPlan:
			if len(step.Prompt) > maxStepPrompt {
				return fmt.Errorf("pipeline %q: step %q is told too much: its own instruction is at most %d bytes", p.label(), step.ID, maxStepPrompt)
			}
		case StepReview:
		case StepContext:
			switch {
			case !filepath.IsAbs(strings.TrimSpace(step.Folder)):
				return fmt.Errorf("pipeline %q: step %q needs the context folder it updates", p.label(), step.ID)
			case strings.TrimSpace(step.Prompt) == "":
				return fmt.Errorf("pipeline %q: step %q needs to say what to do in its folder", p.label(), step.ID)
			case step.OnFail != "" || step.Check || step.Retries != 0:
				// It has no verdict and no check: there is nothing for it to fail and go back from.
				return fmt.Errorf("pipeline %q: step %q updates a folder and cannot be checked, retried or sent back", p.label(), step.ID)
			}
		default:
			return fmt.Errorf("pipeline %q: step %q has unknown kind %q", p.label(), step.ID, step.Kind)
		}
		if step.Retries < 0 || step.Retries > maxRetries {
			return fmt.Errorf("pipeline %q: step %q may be retried between 0 and %d times", p.label(), step.ID, maxRetries)
		}
		kinds[step.ID] = step.Kind
	}
	for at, step := range p.Steps {
		if (step.Ask || step.ObjectTo != "") && !step.Kind.heeds() {
			return fmt.Errorf("pipeline %q: step %q neither plans nor writes, so it cannot ask or object", p.label(), step.ID)
		}
		if step.ObjectTo != "" {
			// Only what came before can have been answered, and only prose can be answered again.
			objected := p.index(step.ObjectTo)
			if objected < 0 || objected >= at || !p.Steps[objected].Kind.heeds() {
				return fmt.Errorf("pipeline %q: step %q objects to %q, which is not an earlier step that plans or writes", p.label(), step.ID, step.ObjectTo)
			}
		}
		target := step.OnFail
		if target == "" {
			target = step.ID
		}
		kind, found := kinds[target]
		switch {
		case !found:
			return fmt.Errorf("pipeline %q: step %q sends work back to %q, which is not a step", p.label(), step.ID, target)
		case step.Kind == StepReview && kind == StepPlan:
			// A check of a plan reads the plan as it was answered (TASK-042): once something has
			// been written on it, what there is to review is the change.
			if plan := p.index(target); plan >= at || p.afterPlan(plan) <= at {
				return fmt.Errorf("pipeline %q: step %q checks the plan of %q, so it comes right after it, with only other checks of that plan between them",
					p.label(), step.ID, target)
			}
		case step.Kind == StepReview && kind != StepWork:
			return fmt.Errorf("pipeline %q: step %q sends work back to %q, which neither writes nor plans", p.label(), step.ID, target)
		case kind == StepContext && target != step.ID:
			return fmt.Errorf("pipeline %q: step %q sends work back to %q, which updates a folder and not the task", p.label(), step.ID, target)
		}
	}
	return nil
}

// label is what a pipeline is called in a sentence for the person: its name, which a built-in one
// always has, and failing that its id.
func (p Pipeline) label() string {
	if p.Name != "" {
		return p.Name
	}
	return p.ID
}

// checkedPlan is the index of the plan a review step checks (TASK-042): the step it sends its
// requirements back to, when that is a plan. False for a review of a change, and for any other step.
func (p Pipeline) checkedPlan(step Step) (int, bool) {
	if step.Kind != StepReview {
		return 0, false
	}
	plan := p.index(step.OnFail)
	if plan < 0 || p.Steps[plan].Kind != StepPlan {
		return 0, false
	}
	return plan, true
}

// afterPlan is the index of the first step after the plan at index and the checks of it that
// follow it: where the run goes on once the plan stands.
func (p Pipeline) afterPlan(plan int) int {
	at := plan + 1
	for at < len(p.Steps) {
		if checked, checks := p.checkedPlan(p.Steps[at]); !checks || checked != plan {
			break
		}
		at++
	}
	return at
}

// closingAt is the index of the first of the context steps the pipeline ends with — its closing —
// and the number of its steps when it ends with none.
func (p Pipeline) closingAt() int {
	at := len(p.Steps)
	for at > 0 && p.Steps[at-1].Kind == StepContext {
		at--
	}
	return at
}

// groupable reports whether a race or a team may run the pipeline (TASK-020): every context step
// it has is part of its closing, which a group runs once, and something comes before the closing
// for each of its tasks to do. A context step anywhere else would be run by all of them at once,
// each writing to the same folder.
func (p Pipeline) groupable() bool {
	closing := p.closingAt()
	return closing > 0 && !slices.ContainsFunc(p.Steps[:closing], func(step Step) bool { return step.Kind == StepContext })
}

// ErrContextStepInGroup refuses a race or a team run through a pipeline whose tasks would each
// update a context folder.
var ErrContextStepInGroup = errors.New("a pipeline that updates a context folder before its last steps runs one task at a time: it cannot be used for a race or a team")

// ErrNothingWritten refuses a race or a team run through a pipeline none of whose steps writes
// (TASK-035): a race compares changes and a team merges them, and there would be none.
var ErrNothingWritten = errors.New("a pipeline that only reads leaves nothing to compare or merge: it cannot be used for a race or a team")

// inGroup is why a race or a team may not run the pipeline, nil when it may.
func (p Pipeline) inGroup() error {
	switch {
	case !p.groupable():
		return ErrContextStepInGroup
	case !slices.ContainsFunc(p.Steps, func(step Step) bool { return step.Kind == StepWork }):
		return ErrNothingWritten
	}
	return nil
}

func (p Pipeline) index(stepID string) int {
	for i, step := range p.Steps {
		if step.ID == stepID {
			return i
		}
	}
	return -1
}

// Progress is where a task's pipeline stands, as the renderer reads it.
type Progress struct {
	// Step is the step it is on, or stopped at.
	Step string `json:"step"`
	// StepIndex counts from 1; Steps is how many there are.
	StepIndex int `json:"step_index"`
	Steps     int `json:"steps"`
	// Attempt is which try at Step this is, from 1.
	Attempt int `json:"attempt"`
	// Dispatches is how many turns this run of the pipeline has started.
	Dispatches int `json:"dispatches"`
	// State is `running`, `paused`, `done` or `halted`.
	State string `json:"state"`
	// Note says why it halted or paused, in a sentence for the person.
	Note string `json:"note"`
	// ResumeAt is when a paused pipeline goes on by itself (TASK-016); null in any other state.
	ResumeAt *time.Time `json:"resume_at"`
	// Updated is what the run's context steps left uncommitted in their folders (TASK-020). Never
	// nil on the wire: the store sees to it.
	Updated []FolderUpdate `json:"updated"`
	// Asks is how many times Step has stopped to ask the person in this run (TASK-022), kept so the
	// count survives the halt each question is.
	Asks int `json:"asks"`
	// Questions is what Step asked when the run halted for an answer (TASK-041): each question with
	// its choices and the one recommended, for the person to answer by choosing. Note says the same
	// in a sentence, for the card. Empty in any other state, and never nil on the wire.
	Questions []Question `json:"questions"`
	// Review is how the run's last review read, for the card to say at a glance (TASK-024); null
	// until a review step has answered.
	Review *ReviewTally `json:"review"`
	// Awaiting is what a halted run waits for besides an answer: AwaitingPlan when its plan is the
	// person's to approve (TASK-028), AwaitingRefused when its step was refused something that is
	// theirs to decide on (TASK-044), "" otherwise. ApprovePlan is the run having been started to
	// stop for its plan, kept so that a plan asked to be changed is waited on again.
	Awaiting    string `json:"awaiting"`
	ApprovePlan bool   `json:"approve_plan"`
	// Provider, Model and Effort are what the run was started with (TASK-034): what its steps work
	// on where their own agent names none. Kept so that a run gone on with after a halt or a pause
	// — by the person, or by itself when its quota is back — works on what it was started with.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
}

// AwaitingPlan is Progress.Awaiting for a plan nobody has approved yet.
const AwaitingPlan = "plan"

// AwaitingRefused is Progress.Awaiting for a step that finished after being refused something
// (TASK-044): the person allows it and has the step repeated, or goes on without it.
const AwaitingRefused = "refused"

// maxRefusedInNote bounds the refusals a halt's note names: the card's note, not the list — that
// one is the turn's own, in full.
const maxRefusedInNote = 5

// refusedAwaits is the note of a run halted because its step was refused something.
func refusedAwaits(step Step, refused []Refused) string {
	var note strings.Builder
	fmt.Fprintf(&note, "Step %q finished, but it was refused %d thing(s) nobody was there to approve:\n", step.ID, len(refused))
	for at, refusal := range refused {
		if at == maxRefusedInNote {
			fmt.Fprintf(&note, "- … and %d more\n", len(refused)-at)
			break
		}
		fmt.Fprintf(&note, "- %s: %s\n", refusal.Tool, firstOf(refusal.What, "(not said)"))
	}
	note.WriteString("\nAllow what it needs and have the step repeated, or go on without it.")
	return note.String()
}

// planAwaits is the note of a run halted for its plan to be approved.
const planAwaits = "The plan is ready and nothing has been changed yet: approve it to go on, ask for changes to it, or reject it."

// ReviewTally is a verdict by its counts: what the card says without the verdict's text.
type ReviewTally struct {
	// Verdict is "ok" or "fix".
	Verdict string `json:"verdict"`
	Must    int    `json:"must"`
	Should  int    `json:"should"`
	Nit     int    `json:"nit"`
}

// The states of a pipeline's progress.
const (
	ProgressRunning = "running"
	// ProgressPaused is waiting for the engine's quota: nothing is running, and nobody is needed.
	ProgressPaused = "paused"
	ProgressDone   = "done"
	ProgressHalted = "halted"
	// ProgressPlanned is a team's plan waiting for the person to read it (TASK-018).
	ProgressPlanned = "planned"
)

// ---- roles (TASK-011) -------------------------------------------------------------------------

// Role is who does a step: a few sentences added to what every unattended turn is told.
type Role struct {
	ID     string `json:"id"`
	Prompt string `json:"prompt"`
	// Provider and Model are an override a workspace agent carries; blank means as routed.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	// Effort is the reasoning effort a workspace agent asks for (TASK-034); blank is whatever the
	// task was started with, and failing that the engine's own default.
	Effort string `json:"effort"`
}

// roleIDsInOrder are the built-in roles, in the order they are offered. Each has its words in
// `prompts/role-<id>.txt`.
var roleIDsInOrder = []string{"lead", "architect", "developer", "backend", "frontend", "qa", "reviewer", "security"}

// Roles are the built-in ones. A few sentences each, on purpose (TASK-038): what the role cares
// about, what it hands over and what it leaves alone — not how to work, which the repository's own
// instructions and the step's prompt say.
func Roles() []Role {
	roles := make([]Role, 0, len(roleIDsInOrder))
	for _, id := range roleIDsInOrder {
		roles = append(roles, Role{ID: id, Prompt: brief("role-" + id)})
	}
	return roles
}

// SuggestedAgent is an agent a workspace can be given for one of the built-in roles (TASK-036): the
// role's own words, for the person to make theirs, under a name and with an effort that suits it.
type SuggestedAgent struct {
	Name   string
	Role   string
	Prompt string
	Effort string
}

// SuggestedAgents is the roster a workspace can be given: one agent for each built-in role, in the
// roles' order. None names an engine or a model — the agent works on whatever is routed.
//
// The efforts are where thinking longer pays: deciding what to build and judging what was built
// are read by everything after them, while the writing itself is checked by the project's own
// verification and by a reviewer.
func SuggestedAgents() []SuggestedAgent {
	casting := map[string]struct{ name, effort string }{
		"lead":      {"Tech lead", "high"},
		"architect": {"Architect", "high"},
		"developer": {"Developer", "medium"},
		"backend":   {"Backend developer", "medium"},
		"frontend":  {"Frontend developer", "medium"},
		"qa":        {"QA", "medium"},
		"reviewer":  {"Reviewer", "high"},
		"security":  {"Security reviewer", "high"},
	}
	roles := Roles()
	out := make([]SuggestedAgent, 0, len(roles))
	for _, role := range roles {
		cast, known := casting[role.ID]
		if !known {
			// A role added without a line above still gets its agent, called by its id.
			cast.name = role.ID
		}
		out = append(out, SuggestedAgent{Name: cast.name, Role: role.ID, Prompt: role.Prompt, Effort: cast.effort})
	}
	return out
}

func builtinRole(id string) (Role, bool) {
	for _, role := range Roles() {
		if strings.EqualFold(role.ID, id) {
			return role, true
		}
	}
	return Role{}, false
}

// ---- the reviewer's verdict (TASK-010) --------------------------------------------------------

// answerShape is the last paragraph of a prompt whose answer is read as an object. An engine that
// can be held to a schema is (AI-061); one that cannot — OpenCode, agy — only knows the shape if
// the prompt says it, and answers in prose otherwise.
func answerShape(example string) string {
	return "\n\nAnswer with one JSON object and nothing else — no prose around it, no code fence — of exactly this shape:\n" + example
}

// VerdictShape is the verdict as a reviewer is shown it.
const VerdictShape = `{"verdict": "ok" or "fix", "must": [{"file": "path/in/the/repo", "line": 1, "text": "what must change"}], "should": [], "nit": []}`

// Verdict is a review step's answer.
type Verdict struct {
	// Verdict is "ok" or "fix".
	Verdict string `json:"verdict"`
	// Must is what has to change before the work passes; Should and Nit are notes that do not hold it.
	Must   []Remark `json:"must"`
	Should []Remark `json:"should"`
	Nit    []Remark `json:"nit"`
}

// Remark is one thing a reviewer said, about one place.
type Remark struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// VerdictSchema is the JSON Schema a review step's answer is held to, where the engine can hold it.
const VerdictSchema = `{"type":"object","additionalProperties":false,"required":["verdict","must","should","nit"],"properties":{"verdict":{"type":"string","enum":["ok","fix"]},"must":{"type":"array","items":{"$ref":"#/$defs/remark"}},"should":{"type":"array","items":{"$ref":"#/$defs/remark"}},"nit":{"type":"array","items":{"$ref":"#/$defs/remark"}}},"$defs":{"remark":{"type":"object","additionalProperties":false,"required":["file","line","text"],"properties":{"file":{"type":"string"},"line":{"type":"integer"},"text":{"type":"string"}}}}}`

// remarks writes a list of remarks as lines for a prompt or a card.
func remarks(items []Remark) string {
	var out strings.Builder
	for _, item := range items {
		text := strings.Join(strings.Fields(item.Text), " ")
		if text == "" {
			continue
		}
		switch {
		case item.File != "" && item.Line > 0:
			fmt.Fprintf(&out, "- %s:%d — %s\n", item.File, item.Line, text)
		case item.File != "":
			fmt.Fprintf(&out, "- %s — %s\n", item.File, text)
		default:
			fmt.Fprintf(&out, "- %s\n", text)
		}
	}
	return out.String()
}
