package agenttasks

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/safego"
)

// A team (TASK-014, TASK-015): a lead reads the repository and breaks the task into parts, each
// with a role and what it depends on; the parts are then worked on as a graph — every part whose
// dependencies are in runs at once, each in a worktree of its own made from an integration branch,
// and is merged into that branch when it is done, so the parts that depend on it start from it.
//
// A part is an ordinary task, like a race's contender; the team is what its parts have in common,
// and the task it was started from is the team's card on the board.

const (
	// pipelineTeam is what a team's lead task carries where a pipeline's id goes: its progress is
	// the team's.
	pipelineTeam = "team"
	// maxTeamItems bounds a plan. Every part is at least one agent's turn.
	maxTeamItems = 8
)

// Errors a team's commands return.
var (
	ErrTeamStarted = errors.New("a team starts from a task that has not run yet")
	ErrIsTeam      = errors.New("this task is a team: continue it as one")
	// ErrPlanNotOpen is returned when a plan is changed that is not waiting to be looked at.
	ErrPlanNotOpen = errors.New("this team's plan is not waiting to be reviewed: it can only be changed before its parts start")
)

// The states of a team and of its parts.
const (
	TeamPlanning = "planning"
	// TeamPlanned is a plan waiting for the person: nothing runs until they say so (TASK-018).
	TeamPlanned = "planned"
	TeamRunning = "running"
	TeamDone    = "done"
	TeamHalted  = "halted"

	ItemWaiting  = "waiting"
	ItemRunning  = "running"
	ItemMerged   = "merged"
	ItemFailed   = "failed"
	ItemConflict = "conflict"
)

// TeamRequest starts a team from a task, or goes on with one that halted.
type TeamRequest struct {
	TaskID string `json:"task_id"`
	// Pipeline runs every part through a pipeline instead of one turn; blank is one turn.
	Pipeline string `json:"pipeline"`
	// ReviewPlan holds the team once the lead has answered, so the plan can be read and changed
	// before a turn is spent on any part (TASK-018). It is read when the team is first started,
	// and when one that halted before it had a plan plans again.
	ReviewPlan bool `json:"review_plan"`
	// Provider, Model and Effort are what the lead and every part work on when their own agent
	// names none (TASK-034); blank is as routed. Provider says whose Model is: a model is not
	// handed to a part whose agent is on another engine (castAs). Read when the team is first
	// started and kept with it.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
}

// PlanItem is one part of a lead's plan.
type PlanItem struct {
	ID string `json:"id"`
	// Role is who does it (TASK-011).
	Role  string `json:"role"`
	Title string `json:"title"`
	Goal  string `json:"goal"`
	// DependsOn are the ids of the parts that must be in before this one starts.
	DependsOn []string `json:"depends_on"`
}

// Plan is a lead's answer.
type Plan struct {
	Items   []PlanItem `json:"items"`
	Summary string     `json:"summary"`
}

// PlanSchema is what a lead's answer is held to.
const PlanSchema = `{"type":"object","additionalProperties":false,"required":["items","summary"],"properties":{"items":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["id","role","title","goal","depends_on"],"properties":{"id":{"type":"string"},"role":{"type":"string"},"title":{"type":"string"},"goal":{"type":"string"},"depends_on":{"type":"array","items":{"type":"string"}}}}},"summary":{"type":"string"}}}`

// PlanShape is the plan as a lead is shown it (see answerShape).
const PlanShape = `{"items": [{"id": "a", "role": "developer", "title": "short name", "goal": "everything the agent is told", "depends_on": []}], "summary": "the approach"}`

// validate refuses a plan that could not be run, before a turn is spent on any part of it: no
// parts or too many, a part without an id, a title or a goal, an id used twice, a dependency on a
// part that is not there or on itself, or dependencies that go round in a circle.
func (p Plan) validate() error {
	if len(p.Items) == 0 || len(p.Items) > maxTeamItems {
		return fmt.Errorf("a plan has between 1 and %d parts, this one has %d", maxTeamItems, len(p.Items))
	}
	known := make(map[string]bool, len(p.Items))
	for _, item := range p.Items {
		switch {
		case strings.TrimSpace(item.ID) == "":
			return errors.New("a part of the plan has no id")
		case known[item.ID]:
			return fmt.Errorf("the plan names part %q twice", item.ID)
		case strings.TrimSpace(item.Title) == "" || strings.TrimSpace(item.Goal) == "":
			return fmt.Errorf("part %q of the plan has no title or no goal", item.ID)
		}
		known[item.ID] = true
	}
	for _, item := range p.Items {
		for _, dependency := range item.DependsOn {
			switch {
			case dependency == item.ID:
				return fmt.Errorf("part %q of the plan depends on itself", item.ID)
			case !known[dependency]:
				return fmt.Errorf("part %q of the plan depends on %q, which is not a part", item.ID, dependency)
			}
		}
	}

	// What is left once every part whose dependencies are in has been taken, over and over, is a circle.
	in := make(map[string]bool, len(p.Items))
	for progressed := true; progressed; {
		progressed = false
		for _, item := range p.Items {
			if !in[item.ID] && allIn(item.DependsOn, in) {
				in[item.ID], progressed = true, true
			}
		}
	}
	if len(in) != len(p.Items) {
		return errors.New("the plan's dependencies go round in a circle")
	}
	return nil
}

func allIn(ids []string, in map[string]bool) bool {
	for _, id := range ids {
		if !in[id] {
			return false
		}
	}
	return true
}

// TeamItem is a part of a team's plan and where it stands.
type TeamItem struct {
	PlanItem
	// TaskID is the task working on it; "" before it starts.
	TaskID string `json:"task_id"`
	State  string `json:"state"`
	// Note says why it failed or what it conflicted on.
	Note string `json:"note"`
}

// Team is a lead's plan being carried out, as the renderer reads it.
type Team struct {
	GroupID string `json:"group_id"`
	// TaskID is the task the team was started from: its card on the board.
	TaskID string `json:"task_id"`
	Repo   string `json:"repo"`
	// Branch is the integration branch every finished part is merged into; "" before the plan.
	Branch   string     `json:"branch"`
	Pipeline string     `json:"pipeline"`
	Items    []TeamItem `json:"items"`
	State    string     `json:"state"`
	// Note says why it halted.
	Note    string `json:"note"`
	Summary string `json:"summary"`
	// ReviewPlan is whether the plan waits for the person before its parts start (TASK-018).
	ReviewPlan bool `json:"review_plan"`
	// Provider, Model and Effort are what the team was started with (TASK-034): the lead's and
	// every part's, unless the workspace's agent for that role names its own.
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
	// ClosingSteps is how many context steps the pipeline ends with, which the team runs once all
	// its parts are in (TASK-020); Closing is what the ones that ran left in their folders.
	ClosingSteps int            `json:"closing_steps"`
	Closing      []FolderUpdate `json:"closing"`
}

// startedWith is the engine, model and effort the team was started with, as the request a turn of
// its own — the lead's, the closing's — is cast from (castAs).
func (t *Team) startedWith() StartRequest {
	return StartRequest{Provider: t.Provider, Model: t.Model, Effort: t.Effort}
}

// Team answers a team by its group, or nil when the group is not a team that has a state yet.
func (r *Runner) Team(ctx context.Context, groupID string) (*Team, error) {
	var team Team
	kind, known, err := r.store.GroupState(ctx, groupID, &team)
	if err != nil || !known || kind != GroupTeam {
		return nil, err
	}
	if team.Closing == nil {
		team.Closing = make([]FolderUpdate, 0) // a team stored before it had a closing
	}
	for i := range team.Closing {
		if team.Closing[i].Files == nil {
			team.Closing[i].Files = make([]FolderFile, 0)
		}
	}
	return &team, nil
}

// StartTeam makes a task a team's — a lead plans it and its parts are worked on — or goes on with
// a team that halted, trying again the parts that did not get in. It answers the task; the team
// outlives the call.
func (r *Runner) StartTeam(ctx context.Context, request TeamRequest) (Task, error) {
	task, err := r.store.Get(ctx, request.TaskID)
	if err != nil {
		return Task{}, err
	}
	closingSteps := 0
	if request.Pipeline != "" {
		pipeline, err := r.store.Pipeline(ctx, task.WorkspaceID, request.Pipeline)
		if err != nil {
			return Task{}, err
		}
		if err := pipeline.inGroup(); err != nil {
			return Task{}, err
		}
		closingSteps = len(pipeline.Steps) - pipeline.closingAt()
	}

	var team Team
	if task.GroupID != "" {
		existing, err := r.Team(ctx, task.GroupID)
		if err != nil {
			return Task{}, err
		}
		if existing == nil || existing.TaskID != task.ID || (existing.State != TeamHalted && existing.State != TeamPlanned) {
			return Task{}, ErrTeamStarted
		}
		team = *existing
		if len(team.Items) == 0 {
			team.ReviewPlan = request.ReviewPlan
		}
		for i := range team.Items {
			if team.Items[i].State != ItemMerged {
				// Tried again by a task of its own; the one that failed stays on the board.
				team.Items[i].State, team.Items[i].Note, team.Items[i].TaskID = ItemWaiting, "", ""
			}
		}
		// A team that halted before it had a plan plans again.
		team.State, team.Note = TeamRunning, ""
		if len(team.Items) == 0 {
			team.State = TeamPlanning
		}
	} else {
		switch {
		case task.Run != nil || task.ConsoleKey != "":
			return Task{}, ErrTeamStarted
		case task.ProjectID == nil:
			return Task{}, ErrNoProject
		}
		repo, err := r.place.ProjectPath(ctx, *task.ProjectID)
		if err != nil {
			return Task{}, err
		}
		groupID, err := r.store.CreateGroup(ctx, task.WorkspaceID, GroupTeam)
		if err != nil {
			return Task{}, err
		}
		if err := r.store.JoinGroup(ctx, task.ID, groupID); err != nil {
			return Task{}, err
		}
		task.GroupID = groupID
		team = Team{
			GroupID: groupID, TaskID: task.ID, Repo: repo, Pipeline: request.Pipeline,
			Items: make([]TeamItem, 0, maxTeamItems), State: TeamPlanning, ReviewPlan: request.ReviewPlan,
			Provider: strings.TrimSpace(request.Provider), Model: strings.TrimSpace(request.Model), Effort: strings.TrimSpace(request.Effort),
			ClosingSteps: closingSteps, Closing: make([]FolderUpdate, 0, closingSteps),
		}
	}

	// Under the task's own id: stopping the card, or deleting it, stops the team.
	teamCtx, err := r.claim(ctx, task.ID, false)
	if err != nil {
		return Task{}, err
	}
	task.Status, task.Result = StatusActive, ""
	if _, err := r.store.Save(ctx, task); err != nil {
		r.release(task.ID)
		return Task{}, err
	}
	if err := r.store.SetGroupState(ctx, team.GroupID, team); err != nil {
		r.release(task.ID)
		return Task{}, err
	}
	r.teamProgress(ctx, &team)

	safego.Go("agent-team", func() {
		defer r.release(task.ID)
		r.runTeam(teamCtx, &team, task)
	})
	return r.store.Get(ctx, task.ID)
}

// runTeam is the team, start to finish: the plan, when there is none yet, and then its parts.
func (r *Runner) runTeam(ctx context.Context, team *Team, lead Task) {
	r.announce(ctx, lead.ID)
	if team.State == TeamPlanning {
		if err := r.plan(ctx, team, lead); err != nil {
			r.endTeam(ctx, team, TeamHalted, err.Error())
			return
		}
		if team.ReviewPlan {
			// Nothing runs until the person has looked: the card waits on them, and starting the
			// team again is what carries the plan out.
			r.endTeam(ctx, team, TeamPlanned, "")
			return
		}
		team.State = TeamRunning
		r.saveTeam(ctx, team)
	}
	r.schedule(ctx, team, lead)

	merged := 0
	note := ""
	for _, item := range team.Items {
		switch {
		case item.State == ItemMerged:
			merged++
		case note == "" && item.Note != "":
			note = fmt.Sprintf("%q: %s", item.Title, item.Note)
		}
	}
	if merged == len(team.Items) {
		// What the pipeline ends by doing to its context folders is done once, on all of it (TASK-020).
		if err := r.closeTeam(ctx, team, lead); err != nil {
			r.endTeam(ctx, team, TeamHalted,
				fmt.Sprintf("all %d parts are in %s; the closing did not finish: %s", merged, team.Branch, err.Error()))
			return
		}
		var result strings.Builder
		result.WriteString(strings.TrimSpace(team.Summary + fmt.Sprintf("\n\n%d parts merged into %s.", merged, team.Branch)))
		for _, update := range team.Closing {
			result.WriteString("\n\n" + update.account())
		}
		r.endTeam(ctx, team, TeamDone, "")
		r.settle(ctx, lead.ID, StatusReview, result.String())
		r.announce(ctx, lead.ID)
		return
	}
	if note == "" {
		note = "stopped"
	}
	r.endTeam(ctx, team, TeamHalted, fmt.Sprintf("%d of %d parts are in %s; %s", merged, len(team.Items), team.Branch, note))
}

// ---- the lead (TASK-014) ----------------------------------------------------------------------

// plan asks the lead for the plan, validates it and makes the branch its parts are merged into.
func (r *Runner) plan(ctx context.Context, team *Team, lead Task) error {
	role := r.roleOf(ctx, lead.WorkspaceID, "lead")
	plan, err := r.askLead(ctx, team, lead, role, leadPrompt(lead), "")
	if err != nil {
		return err
	}

	forkCtx, cancel := after(ctx, time.Minute)
	defer cancel()
	name := strings.Replace(worktreeName(lead.Title, time.Now()), "task-", "team-", 1)
	branch, err := r.place.Fork(forkCtx, team.Repo, name)
	if err != nil {
		return fmt.Errorf("the integration branch could not be made: %w", err)
	}

	team.Branch = branch
	team.adopt(plan)
	return nil
}

// leadPrompt is what the lead is asked.
func leadPrompt(lead Task) string {
	rules := strings.NewReplacer("{{max}}", strconv.Itoa(maxTeamItems), "{{roles}}", strings.Join(roleIDs(), ", ")).
		Replace(brief("lead"))
	return rules + "\n\nTask:\n" + goalOf(lead) + answerShape(PlanShape)
}

// askLead takes one turn of the lead's and answers the plan it holds. A plan that cannot be read,
// or that validate refuses, is asked for once more in the same conversation — session is that
// conversation, "" on the first asking — told why: the lead has read the repository already, and
// naming a dependency that is not a part is cheaper to correct than to halt a team for.
func (r *Runner) askLead(ctx context.Context, team *Team, lead Task, role Role, prompt, session string) (Plan, error) {
	saveCtx, cancel := after(ctx, 10*time.Second)
	run, err := r.store.BeginRun(saveCtx, Run{
		TaskID: lead.ID, State: RunQueued, Step: "lead", RepoPath: team.Repo, WorkPath: team.Repo,
		SessionID: session, Prompt: prompt,
	})
	cancel()
	if err != nil {
		return Plan{}, fmt.Errorf("the lead's turn could not be recorded: %w", err)
	}

	turn := Turn{
		Prompt: run.Prompt, SystemPrompt: withRole(ReadOnlySystemPrompt, role), WorkDir: team.Repo, SessionID: session,
		ReadOnly: true, Schema: PlanSchema,
	}
	turn.Provider, turn.Model, turn.Effort = castAs(role, team.startedWith())
	run = r.turn(ctx, run, turn)
	switch {
	case run.State == RunStopped:
		return Plan{}, errors.New("stopped")
	case run.State != RunDone:
		return Plan{}, fmt.Errorf("the lead's turn failed: %s", run.Error)
	}

	plan, ok := parsePlan(run.Text)
	refused := errors.New("the lead's answer could not be read as a plan")
	why := "it could not be read as a plan"
	if ok {
		if refused = plan.validate(); refused == nil {
			return plan, nil
		}
		why = refused.Error()
	}
	if session != "" || run.SessionID == "" {
		return Plan{}, refused
	}
	return r.askLead(ctx, team, lead, role, repair(why, PlanShape), run.SessionID)
}

// adopt makes a validated plan the team's: every part waiting, none started.
func (t *Team) adopt(plan Plan) {
	t.Summary = strings.TrimSpace(plan.Summary)
	t.Items = make([]TeamItem, 0, len(plan.Items))
	for _, item := range plan.Items {
		if item.DependsOn == nil {
			item.DependsOn = make([]string, 0)
		}
		if _, known := builtinRole(item.Role); !known {
			item.Role = "developer" // a role nobody has is no role: the default writes it
		}
		t.Items = append(t.Items, TeamItem{PlanItem: item, State: ItemWaiting})
	}
}

// SavePlan replaces the plan of a team that is waiting for it to be reviewed (TASK-018), held to
// what a lead's own answer is held to, and answers the team. Nothing has run yet, so nothing is
// lost; a plan whose parts have started is not changed.
func (r *Runner) SavePlan(ctx context.Context, groupID string, plan Plan) (*Team, error) {
	team, err := r.Team(ctx, groupID)
	if err != nil {
		return nil, err
	}
	if team == nil {
		return nil, ErrGroupNotFound
	}
	if team.State != TeamPlanned {
		return nil, ErrPlanNotOpen
	}
	for i := range plan.Items {
		plan.Items[i].ID = strings.TrimSpace(plan.Items[i].ID)
		plan.Items[i].Title = strings.TrimSpace(plan.Items[i].Title)
		plan.Items[i].Goal = strings.TrimSpace(plan.Items[i].Goal)
	}
	if err := plan.validate(); err != nil {
		return nil, err
	}
	for _, item := range plan.Items {
		if len(item.Title) > titleLimit || len(item.Goal) > goalLimit {
			return nil, fmt.Errorf("part %q of the plan is too long: a title holds %d bytes and a goal %d", item.ID, titleLimit, goalLimit)
		}
	}
	team.adopt(plan)
	if err := r.store.SetGroupState(ctx, team.GroupID, team); err != nil {
		return nil, err
	}
	r.teamProgress(ctx, team)
	r.announce(ctx, team.TaskID)
	return team, nil
}

func roleIDs() []string {
	roles := Roles()
	ids := make([]string, 0, len(roles))
	for _, role := range roles {
		if role.ID != "lead" {
			ids = append(ids, role.ID)
		}
	}
	return ids
}

func parsePlan(text string) (Plan, bool) {
	// An object with no parts is not told from prose's braces here: it is a plan, and validate
	// says what is wrong with it.
	return readAnswer(text, func(plan Plan) bool { return plan.Items != nil })
}

// ---- the parts (TASK-015) ---------------------------------------------------------------------

// itemResult is how a part's work ended.
type itemResult struct {
	index int
	// branch and path are where it worked, when it finished.
	branch, path string
	// note is why it did not finish; "" when it did.
	note string
}

// schedule works the plan as a graph: every part whose dependencies are merged is started, and
// each one that finishes is merged before anything that waited on it starts. It returns when
// nothing is running and nothing more can start.
//
// The team's state is only ever touched from here; the parts' goroutines answer on a channel.
func (r *Runner) schedule(ctx context.Context, team *Team, lead Task) {
	results := make(chan itemResult)
	running := 0
	for {
		merged := make(map[string]bool, len(team.Items))
		for _, item := range team.Items {
			merged[item.ID] = item.State == ItemMerged
		}
		for i := range team.Items {
			item := &team.Items[i]
			if ctx.Err() != nil || item.State != ItemWaiting || !allIn(item.DependsOn, merged) {
				continue
			}
			if err := r.launch(ctx, team, lead, i, results); err != nil {
				item.State, item.Note = ItemFailed, err.Error()
				continue
			}
			running++
		}
		r.saveTeam(ctx, team)
		if running == 0 {
			return
		}

		result := <-results
		running--
		r.land(ctx, team, result)
		r.saveTeam(ctx, team)
	}
}

// launch makes the task a part is worked on by and starts it, from the integration branch.
func (r *Runner) launch(ctx context.Context, team *Team, lead Task, index int, results chan<- itemResult) error {
	item := &team.Items[index]
	saveCtx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	task, err := r.store.Save(saveCtx, Task{
		WorkspaceID: lead.WorkspaceID, ProjectID: lead.ProjectID, GroupID: team.GroupID,
		Title: contenderTitle(lead.Title, item.Title), Goal: partGoal(lead, team, index, r.delivered(ctx, team, index)),
	})
	if err != nil {
		return err
	}
	item.TaskID, item.State, item.Note = task.ID, ItemRunning, ""

	request := StartRequest{
		TaskID: task.ID, Worktree: true, Base: team.Branch, Role: item.Role, Pipeline: team.Pipeline,
		Provider: team.Provider, Model: team.Model, Effort: team.Effort,
	}
	safego.Go("agent-team-part", func() {
		results <- r.runPart(ctx, request, index)
	})
	return nil
}

// runPart works one part to its end, in the scheduler's stead, and answers how it ended.
func (r *Runner) runPart(ctx context.Context, request StartRequest, index int) itemResult {
	result := itemResult{index: index}
	task, work, err := r.begin(ctx, request, true)
	if err != nil {
		result.note = err.Error()
		return result
	}
	work()
	r.release(task.ID)

	readCtx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	final, err := r.store.Get(readCtx, task.ID)
	switch {
	case err != nil:
		result.note = err.Error()
	case final.Status == StatusReview && final.Run != nil && final.Run.Branch != "":
		result.branch, result.path = final.Run.Branch, final.Run.WorkPath
	case final.Progress != nil && final.Progress.Note != "":
		result.note = final.Progress.Note
	case final.Run != nil && final.Run.Error != "":
		result.note = final.Run.Error
	default:
		result.note = "stopped"
	}
	return result
}

// land is what a part's end means: finished work is merged into the integration branch — and its
// worktree, which then holds nothing the branch does not, is removed — and anything else is left
// where it is, for the person.
func (r *Runner) land(ctx context.Context, team *Team, result itemResult) {
	item := &team.Items[result.index]
	if result.note != "" {
		item.State, item.Note = ItemFailed, result.note
		return
	}
	mergeCtx, cancel := after(ctx, 2*time.Minute)
	defer cancel()
	conflicts, err := r.place.Merge(mergeCtx, team.Repo, result.branch, team.Branch)
	switch {
	case err != nil:
		item.State, item.Note = ItemFailed, "could not be merged: "+err.Error()
		return
	case len(conflicts) > 0:
		// One try at settling it, by the agent whose part it is; never a second (TASK-019).
		if why := r.reconcile(ctx, team, item, result); why != "" {
			item.State = ItemConflict
			item.Note = fmt.Sprintf("conflicts with what is already merged: %s — settling it automatically did not work: %s",
				strings.Join(conflicts, ", "), why)
			return
		}
	}
	item.State, item.Note = ItemMerged, ""
	// Removing it is forced, so it is only done to a worktree that holds nothing the branch does
	// not: one with uncommitted files — what the project's check wrote, or anything a commit did
	// not take — is kept, as is one that cannot be read. Either is listed with the project's
	// other worktrees, where the person sees what it holds and discards it.
	if pending, err := r.place.Pending(mergeCtx, result.path); err == nil && pending == 0 {
		// Best effort: a worktree left behind is listed with the others, where it can be discarded.
		_ = r.place.Discard(mergeCtx, team.Repo, result.path)
	}
	if task, err := r.store.Get(mergeCtx, item.TaskID); err == nil {
		r.settle(mergeCtx, item.TaskID, StatusDone, task.Result)
		r.announce(mergeCtx, item.TaskID)
	}
}

// stepConflict is the step a part's turn carries when it settles a conflict (TASK-019).
const stepConflict = "conflict"

// reconcile is the one automatic try at a part that conflicts with what the team already merged:
// the integration branch is merged into the part's own checkout, the agent that wrote the part
// settles the conflicts in its own conversation, the project's verification command is run, the
// merge is committed, and the part is merged again. It answers "" when the part is in, and why not
// otherwise — the checkout then back at the part's own last commit, for the person.
func (r *Runner) reconcile(ctx context.Context, team *Team, item *TeamItem, result itemResult) string {
	if ctx.Err() != nil {
		return "stopped"
	}
	readCtx, cancel := after(ctx, 10*time.Second)
	task, err := r.store.Get(readCtx, item.TaskID)
	cancel()
	if err != nil || task.Run == nil {
		return "the part's last turn could not be read"
	}
	last := *task.Run

	mergeCtx, cancel := after(ctx, 2*time.Minute)
	files, err := r.place.MergeInto(mergeCtx, result.path, team.Branch)
	cancel()
	if err != nil {
		return "the team's branch could not be merged into the part's checkout: " + err.Error()
	}
	abandon := func(why string) string {
		undoCtx, cancel := after(ctx, time.Minute)
		defer cancel()
		if err := r.place.Abandon(undoCtx, result.path); err != nil {
			return why + " (and the unfinished merge could not be undone: " + err.Error() + ")"
		}
		return why
	}

	if len(files) > 0 {
		saveCtx, cancel := after(ctx, 10*time.Second)
		run, err := r.store.BeginRun(saveCtx, Run{
			TaskID: task.ID, State: RunQueued, Step: stepConflict, SessionID: last.SessionID,
			RepoPath: last.RepoPath, WorkPath: last.WorkPath, Branch: last.Branch, Base: last.Base,
			Prompt: "Your part is finished, but it conflicts with work other members of the team finished meanwhile. " +
				"Their work has been merged into this checkout and the merge is unfinished: these files carry conflict markers " +
				"(<<<<<<<, =======, >>>>>>>):\n\n- " + strings.Join(files, "\n- ") + "\n\n" +
				"Settle every conflict so that BOTH intentions hold: what your part does and what theirs does. " +
				"Do not drop their change to keep yours, nor yours to keep theirs; read both sides and what calls them. " +
				"Leave no conflict marker in any file. Edit only what the conflicts need. " +
				"Do not commit, do not abort the merge and do not run any other git command that changes history: " +
				"the merge is committed for you once you are done.",
		})
		cancel()
		if err != nil {
			return abandon("the turn could not be recorded: " + err.Error())
		}
		r.settle(ctx, task.ID, StatusActive, task.Result)
		role := r.roleOf(ctx, task.WorkspaceID, item.Role)
		run = r.turn(ctx, run, Turn{
			Prompt: run.Prompt, SystemPrompt: withRole(SystemPrompt, role), WorkDir: last.WorkPath, SessionID: last.SessionID,
			Provider: last.Provider, Model: last.Model, Effort: last.Effort,
		})
		r.settle(ctx, task.ID, StatusReview, task.Result)
		r.announce(ctx, task.ID)
		switch {
		case run.State == RunStopped:
			return abandon("stopped")
		case run.State != RunDone:
			return abandon("the agent's turn failed: " + run.Error)
		}
		checkCtx, cancel := after(ctx, 30*time.Second)
		left := r.place.Unresolved(checkCtx, result.path, files)
		cancel()
		if len(left) > 0 {
			return abandon("conflict markers were left in " + strings.Join(left, ", "))
		}
	}

	if task.ProjectID != nil {
		if check, has := r.place.Verify(ctx, *task.ProjectID, result.path); has && !check.Passed {
			if ctx.Err() != nil {
				return abandon("stopped")
			}
			return abandon(fmt.Sprintf("the project's verification command failed on the result ($ %s)", check.Command))
		}
	}

	commitCtx, cancel := after(ctx, time.Minute)
	defer cancel()
	if _, err := r.place.Commit(commitCtx, result.path, "merge: bring the team's work into "+subject(task.Title)); err != nil {
		return abandon("the merge could not be committed: " + err.Error())
	}
	again, err := r.place.Merge(commitCtx, team.Repo, result.branch, team.Branch)
	switch {
	case err != nil:
		return "could not be merged: " + err.Error()
	case len(again) > 0:
		return "it conflicts again: " + strings.Join(again, ", ")
	}
	return ""
}

// maxDelivered bounds what a part is told of one part it depends on, in characters: enough for
// what was built and where, in a goal that holds 8000 bytes for everything.
const maxDelivered = 700

// delivered is what the parts a part depends on said of their own work (TASK-038), one line each
// under the part's title, in the plan's order: the part starts from their merged code, and their
// accounts say what that code is called and where it is. A part whose account cannot be read, or
// that left none, is not listed — its code is in the checkout all the same.
func (r *Runner) delivered(ctx context.Context, team *Team, index int) []string {
	needs := team.Items[index].DependsOn
	out := make([]string, 0, len(needs))
	for _, other := range team.Items {
		if other.TaskID == "" || !slices.Contains(needs, other.ID) {
			continue
		}
		readCtx, cancel := after(ctx, 10*time.Second)
		task, err := r.store.Get(readCtx, other.TaskID)
		cancel()
		if err != nil {
			continue
		}
		if account := strings.Join(strings.Fields(task.Result), " "); account != "" {
			out = append(out, "- "+other.Title+": "+clip(account, maxDelivered))
		}
	}
	return out
}

// partGoal is everything a part's agent is told: its own goal, the approach the lead chose for the
// whole team, what the parts it depends on delivered, and enough of the others to stay out of
// their way.
func partGoal(lead Task, team *Team, index int, delivered []string) string {
	item := team.Items[index]
	others := make([]string, 0, len(team.Items))
	for i, other := range team.Items {
		if i != index {
			others = append(others, "- "+other.Title)
		}
	}
	approach := strings.Join(strings.Fields(team.Summary), " ")
	told := func(larger string, delivered []string) string {
		var goal strings.Builder
		goal.WriteString(strings.TrimSpace(item.Goal))
		fmt.Fprintf(&goal, "\n\nYou are one member of a team working on a larger task: %s\n", larger)
		if approach != "" {
			fmt.Fprintf(&goal, "The approach the team follows: %s\n", approach)
		}
		goal.WriteString("Your part is only what is described above. The parts yours depends on are already in the checkout you start from.")
		if len(delivered) > 0 {
			fmt.Fprintf(&goal, "\n\nWhat those parts say they delivered — read that code before you build on it, the code is what is there:\n%s",
				strings.Join(delivered, "\n"))
		}
		if len(others) > 0 {
			// After a list the sentence starts a paragraph; after the sentence above it goes on in it,
			// as it always has.
			lead := " "
			if len(delivered) > 0 {
				lead = "\n\n"
			}
			fmt.Fprintf(&goal, "%sOther members are doing these — do not do them, and do not edit files that belong to them:\n%s",
				lead, strings.Join(others, "\n"))
		}
		return goal.String()
	}

	larger := strings.Join(strings.Fields(goalOf(lead)), " ")
	text := told(larger, delivered)
	if len(text) > goalLimit {
		// The first to give way is what the dependencies said of themselves: their code is in the
		// checkout, where the part is told to read it.
		delivered = nil
		text = told(larger, nil)
	}
	if over := len(text) - goalLimit; over > 0 {
		// Then the larger task, which is background: cut from the end, the text lost its last
		// lines — the list of what the others are doing, the one thing that keeps two agents out
		// of the same files.
		const cut = "…"
		keep := max(len(larger)-over-len(cut), 0)
		text = told(strings.ToValidUTF8(larger[:keep], "")+cut, delivered)
	}
	if len(text) > goalLimit {
		// The part's own goal and the others' titles fill it by themselves; a task holds no more.
		text = strings.ToValidUTF8(text[:goalLimit], "")
	}
	return text
}

// ---- what the board is told -------------------------------------------------------------------

func (r *Runner) saveTeam(ctx context.Context, team *Team) {
	saveCtx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	// A state that cannot be written is one the dialog does not show; the team goes on.
	_ = r.store.SetGroupState(saveCtx, team.GroupID, team)
	r.teamProgress(saveCtx, team)
	r.announce(saveCtx, team.TaskID)
}

func (r *Runner) endTeam(ctx context.Context, team *Team, state, note string) {
	team.State, team.Note = state, note
	r.saveTeam(ctx, team)
}

// teamProgress writes where the team stands onto its card, in a pipeline's terms: the step is
// planning or the parts, and the count is the parts that are in.
func (r *Runner) teamProgress(ctx context.Context, team *Team) {
	progress := Progress{Step: "plan", Steps: len(team.Items), Attempt: 1, State: ProgressRunning, Note: team.Note}
	if team.State != TeamPlanning {
		progress.Step = "parts"
	}
	for _, item := range team.Items {
		if item.State == ItemMerged {
			progress.StepIndex++
		}
	}
	// The closing counts as steps after the parts, and is the step once they are all in.
	if len(team.Items) > 0 && progress.StepIndex == len(team.Items) && len(team.Closing) < team.ClosingSteps {
		progress.Step = stepClosing
	}
	progress.Steps += team.ClosingSteps
	progress.StepIndex += min(len(team.Closing), team.ClosingSteps)
	// On the card as on any task's: the folders, their files, and the way into each.
	progress.Updated = append(make([]FolderUpdate, 0, len(team.Closing)), team.Closing...)
	switch team.State {
	case TeamDone:
		progress.State = ProgressDone
	case TeamHalted:
		progress.State = ProgressHalted
	case TeamPlanned:
		progress.Step, progress.State = "plan", ProgressPlanned
	}
	saveCtx, cancel := after(ctx, 10*time.Second)
	defer cancel()
	_ = r.store.SetPipeline(saveCtx, team.TaskID, pipelineTeam, &progress) // as for a pipeline's progress
}
