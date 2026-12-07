package agenttasks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// A race (TASK-012, TASK-013): one goal given to several agents at once, each in a worktree of its
// own, and then compared — what the project's check says of each, how much each changed, and a
// judge's ranking — so the person keeps one and the rest are thrown away.
//
// A contender is an ordinary task. That is the whole design: it runs, is stopped, is continued in
// a console and is reviewed like any other, and the race is only what its tasks have in common.

const (
	minContenders = 2
	// maxContenders bounds a race: every contender is a whole agent's turn or pipeline, paid for.
	maxContenders = 4
	// judgedDiffChars is how much of each contender's change the judge is shown.
	judgedDiffChars = 60_000
)

// Errors a race's commands return.
var (
	ErrRaceSize    = fmt.Errorf("a race has between %d and %d contenders", minContenders, maxContenders)
	ErrRaceStarted = errors.New("a race starts from a task that has not run yet")
	ErrRaceRunning = errors.New("some contenders are still working; stop them or wait")
	ErrNotInARace  = errors.New("this task is not in a race")
)

// Contender is who runs one copy of the task: an engine, a model and the effort it is asked for
// (TASK-034), each blank for as routed. The same model at two efforts is a race like any other.
type Contender struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Effort   string `json:"effort"`
}

// label is what tells the contender from the others: what it was given, or its place when it was
// given nothing.
func (c Contender) label(position int) string {
	given := make([]string, 0, 3)
	for _, part := range []string{c.Provider, c.Model, c.Effort} {
		if part != "" {
			given = append(given, part)
		}
	}
	if len(given) == 0 {
		return fmt.Sprintf("#%d", position+1)
	}
	return strings.Join(given, " ")
}

// labels names each contender for its card. Two attempts by the same engine and model are a race
// too, and would read the same on the board and in the comparison: those are numbered, in order
// — "claude opus #1", "claude opus #2" — and a name nobody shares is left as it is.
func labels(contenders []Contender) []string {
	shared := make(map[string]int, len(contenders))
	for i, contender := range contenders {
		shared[contender.label(i)]++
	}
	names := make([]string, 0, len(contenders))
	seen := make(map[string]int, len(contenders))
	for i, contender := range contenders {
		name := contender.label(i)
		if shared[name] > 1 {
			seen[name]++
			name = fmt.Sprintf("%s #%d", name, seen[name])
		}
		names = append(names, name)
	}
	return names
}

// RaceRequest starts a race from a task.
type RaceRequest struct {
	TaskID     string      `json:"task_id"`
	Contenders []Contender `json:"contenders"`
	// Pipeline runs every contender through a pipeline instead of one turn; blank is one turn.
	Pipeline string `json:"pipeline"`
}

// Size is how much a contender changed.
type Size struct {
	Files   int `json:"files"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// Standing is one contender in a comparison.
type Standing struct {
	TaskID string `json:"task_id"`
	Title  string `json:"title"`
	// Finished is a contender whose work reached review; only those are ranked.
	Finished bool `json:"finished"`
	// CheckRan is false when the project has no verification command, or the contender did not finish.
	CheckRan    bool    `json:"check_ran"`
	CheckPassed bool    `json:"check_passed"`
	Size        Size    `json:"size"`
	SpentUSD    float64 `json:"spent_usd"`
	// Rank is 1 for the best; 0 is unranked.
	Rank   int    `json:"rank"`
	Reason string `json:"reason"`
	// Label is the letter the judge knew it by — its reasons name the others by theirs; "" for a
	// contender the judge was not shown.
	Label string `json:"label"`
}

// Comparison is what is known of a race's contenders, side by side.
type Comparison struct {
	GroupID   string     `json:"group_id"`
	Standings []Standing `json:"standings"`
	// Winner is the task the judge ranked first; "" when nobody was ranked.
	Winner  string `json:"winner"`
	Summary string `json:"summary"`
	// JudgeNote says why there is no ranking, when there is none.
	JudgeNote  string `json:"judge_note"`
	ComparedAt string `json:"compared_at"`
}

// StartRace turns a task into the first contender of a race, makes a copy of it for each of the
// others, and starts them all. It answers the contenders.
func (r *Runner) StartRace(ctx context.Context, request RaceRequest) ([]Task, error) {
	if len(request.Contenders) < minContenders || len(request.Contenders) > maxContenders {
		return nil, ErrRaceSize
	}
	task, err := r.store.Get(ctx, request.TaskID)
	if err != nil {
		return nil, err
	}
	if request.Pipeline != "" {
		pipeline, err := r.store.Pipeline(ctx, task.WorkspaceID, request.Pipeline)
		if err != nil {
			return nil, err
		}
		if err := pipeline.inGroup(); err != nil {
			return nil, err
		}
	}
	switch {
	case task.Run != nil || task.ConsoleKey != "" || task.GroupID != "":
		return nil, ErrRaceStarted
	case task.ProjectID == nil:
		return nil, ErrNoProject
	}

	groupID, err := r.store.CreateGroup(ctx, task.WorkspaceID, GroupRace)
	if err != nil {
		return nil, err
	}
	title := task.Title
	names := labels(request.Contenders)
	ids := make([]string, 0, len(request.Contenders))
	for i := range request.Contenders {
		entry := Task{
			WorkspaceID: task.WorkspaceID, ProjectID: task.ProjectID, Goal: task.Goal, GroupID: groupID,
			Title: contenderTitle(title, names[i]),
		}
		if i == 0 {
			// The task the race was started from is its first contender, not a card left behind.
			entry.ID, entry.Status = task.ID, task.Status
			if err := r.store.JoinGroup(ctx, task.ID, groupID); err != nil {
				return nil, err
			}
		}
		saved, err := r.store.Save(ctx, entry)
		if err != nil {
			return nil, err
		}
		ids = append(ids, saved.ID)
	}

	// Every contender is started even when one cannot be: the ones that can are still a race, and
	// the one that cannot stays on the board, pending, to be started by hand.
	var failed error
	for i, id := range ids {
		contender := request.Contenders[i]
		_, err := r.Start(ctx, StartRequest{
			TaskID: id, Worktree: true, Provider: contender.Provider, Model: contender.Model, Effort: contender.Effort,
			Pipeline: request.Pipeline,
		})
		if err != nil && failed == nil {
			failed = fmt.Errorf("contender %s could not start: %w", names[i], err)
		}
	}
	tasks, err := r.store.GroupTasks(ctx, groupID)
	if err != nil {
		return nil, err
	}
	return tasks, failed
}

// contenderTitle is the task's title with who is doing it, within what a title may be.
func contenderTitle(title, label string) string {
	suffix := " · " + label
	if room := titleLimit - len(suffix); len(title) > room {
		title = strings.ToValidUTF8(title[:max(room, 0)], "")
	}
	return title + suffix
}

// Race answers the last comparison made of a race, or nil when none was.
func (r *Runner) Race(ctx context.Context, groupID string) (*Comparison, error) {
	var comparison Comparison
	_, known, err := r.store.GroupState(ctx, groupID, &comparison)
	if err != nil || !known {
		return nil, err
	}
	return &comparison, nil
}

// Compare measures a race's contenders and has a judge rank the ones that finished. It waits for
// the judge; what it answers is also stored on the race.
func (r *Runner) Compare(ctx context.Context, groupID string) (Comparison, error) {
	tasks, err := r.contenders(ctx, groupID)
	if err != nil {
		return Comparison{}, err
	}

	comparison := Comparison{GroupID: groupID, Standings: make([]Standing, 0, len(tasks))}
	entries := make([]judged, 0, len(tasks))
	for _, task := range tasks {
		standing := Standing{TaskID: task.ID, Title: task.Title, SpentUSD: task.SpentUSD}
		run := task.Run
		// Finished is work that reached review (or was accepted since) and is still there to read.
		if run != nil && run.Branch != "" && isDir(run.WorkPath) && (task.Status == StatusReview || task.Status == StatusDone) {
			standing.Finished = true
			if size, err := r.place.Measure(ctx, run.WorkPath, run.Base); err == nil {
				standing.Size = size
			}
			if check, has := r.place.Verify(ctx, *task.ProjectID, run.WorkPath); has {
				standing.CheckRan, standing.CheckPassed = true, check.Passed
			}
			entries = append(entries, judged{index: len(comparison.Standings), task: task})
		}
		comparison.Standings = append(comparison.Standings, standing)
	}

	switch len(entries) {
	case 0:
		comparison.JudgeNote = "no contender finished"
	case 1:
		only := &comparison.Standings[entries[0].index]
		only.Rank, only.Reason = 1, "the only contender that finished"
		comparison.Winner = only.TaskID
	default:
		r.rank(ctx, &comparison, entries)
	}

	comparison.ComparedAt = time.Now().UTC().Format(time.RFC3339)
	if err := r.store.SetGroupState(ctx, groupID, comparison); err != nil {
		return Comparison{}, err
	}
	return comparison, nil
}

// Keep ends a race in favour of one contender: the others' worktrees and branches are discarded
// and their tasks deleted. The one kept stays as it is — a task under review, whose worktree is
// merged or handed over like any agent's (AGT-023) — and stands alone from then on. When its
// pipeline ends by updating context folders, it goes on to do that first (TASK-020).
func (r *Runner) Keep(ctx context.Context, taskID string) (Task, error) {
	kept, err := r.store.Get(ctx, taskID)
	if err != nil {
		return Task{}, err
	}
	if kept.GroupID == "" {
		return Task{}, ErrNotInARace
	}
	tasks, err := r.contenders(ctx, kept.GroupID)
	if err != nil {
		return Task{}, err
	}

	for _, task := range tasks {
		if task.ID == kept.ID {
			continue
		}
		// The worktree first: a task deleted with its worktree left behind is work nobody can find.
		if run := task.Run; run != nil && run.Branch != "" && isDir(run.WorkPath) {
			if err := r.place.Discard(ctx, run.RepoPath, run.WorkPath); err != nil {
				return Task{}, fmt.Errorf("discard %s: %w", task.Title, err)
			}
		}
		if err := r.store.Delete(ctx, task.ID); err != nil {
			return Task{}, err
		}
	}
	if err := r.store.JoinGroup(ctx, kept.ID, ""); err != nil {
		return Task{}, err
	}
	if err := r.store.DeleteGroup(ctx, kept.GroupID); err != nil {
		return Task{}, err
	}
	kept, err = r.store.Get(ctx, kept.ID)
	if err != nil {
		return Task{}, err
	}
	// The closing every contender stopped before is run now, by the one that stays (TASK-020).
	if step, index, owed := r.owesClosing(ctx, kept); owed {
		return r.runClosing(ctx, kept, step, index)
	}
	return kept, nil
}

// contenders returns a race's tasks, refusing while any of them is still working.
func (r *Runner) contenders(ctx context.Context, groupID string) ([]Task, error) {
	tasks, err := r.store.GroupTasks(ctx, groupID)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, ErrGroupNotFound
	}
	for _, task := range tasks {
		if task.Run != nil && task.Run.State.live() {
			return nil, ErrRaceRunning
		}
	}
	return tasks, nil
}

// ---- the judge (TASK-013) ---------------------------------------------------------------------

// judged is a finished contender on its way to the judge.
type judged struct {
	// index is its place in the comparison's standings.
	index int
	task  Task
}

// JudgeSchema is what the judge's answer is held to. Contenders are named by letter, so a title
// that reads like an instruction never stands where an id does.
const JudgeSchema = `{"type":"object","additionalProperties":false,"required":["ranking","summary"],"properties":{"ranking":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["id","rank","reason"],"properties":{"id":{"type":"string"},"rank":{"type":"integer"},"reason":{"type":"string"}}}},"summary":{"type":"string"}}}`

// JudgeShape is the ranking as a judge is shown it: an engine that cannot be held to the schema
// only knows the shape if it is told (AI-061).
const JudgeShape = `{"ranking": [{"id": "A", "rank": 1, "reason": "what decided it"}], "summary": "one or two sentences"}`

// judgeRole is what a race's judge is told it is there for (TASK-013, TASK-038).
var judgeRole = brief("judge")

type judgeAnswer struct {
	Ranking []struct {
		ID     string `json:"id"`
		Rank   int    `json:"rank"`
		Reason string `json:"reason"`
	} `json:"ranking"`
	Summary string `json:"summary"`
}

// rank asks a judge for a ranking of the finished contenders and writes it into the comparison. A
// judge that cannot be asked, or whose answer cannot be read, leaves the facts unranked and says why.
func (r *Runner) rank(ctx context.Context, comparison *Comparison, entries []judged) {
	var prompt strings.Builder
	fmt.Fprintf(&prompt, "Task:\n%s\n", goalOf(entries[0].task))
	for i, entry := range entries {
		comparison.Standings[entry.index].Label = letter(i)
		standing := comparison.Standings[entry.index]
		run := entry.task.Run
		changes, err := r.place.Changes(ctx, run.WorkPath, run.Base, judgedDiffChars)
		if err != nil {
			changes = "(the change could not be read: " + err.Error() + ")"
		}
		check := "the project has no check"
		if standing.CheckRan {
			check = "FAILED"
			if standing.CheckPassed {
				check = "passed"
			}
		}
		fmt.Fprintf(&prompt, "\n===== Attempt %s =====\nProject's check: %s\nSize: %d files, +%d −%d lines\nIts own account:\n%s\n\nChange:\n%s\n",
			letter(i), check, standing.Size.Files, standing.Size.Added, standing.Size.Removed, entry.task.Result, changes)
	}

	turn := Turn{
		Prompt: prompt.String() + answerShape(JudgeShape), SystemPrompt: ReadOnlySystemPrompt + "\n\n" + judgeRole,
		WorkDir: entries[0].task.Run.RepoPath, ReadOnly: true, Schema: JudgeSchema,
	}
	outcome, err := r.ask(ctx, turn)
	if err != nil {
		comparison.JudgeNote = "the judge could not be asked: " + err.Error()
		return
	}
	answer, ok := parseJudge(outcome.Text)
	if !ok && outcome.SessionID != "" {
		// Once more, in the conversation that has read every attempt: only the answer is missing.
		turn.Prompt, turn.SessionID = repair("it could not be read as a ranking", JudgeShape), outcome.SessionID
		if outcome, err = r.ask(ctx, turn); err == nil {
			answer, ok = parseJudge(outcome.Text)
		}
	}
	if !ok {
		comparison.JudgeNote = "the judge's answer could not be read as a ranking"
		return
	}

	best := 0
	for _, ranked := range answer.Ranking {
		at := strings.Index("ABCD", strings.ToUpper(strings.TrimSpace(ranked.ID)))
		if at < 0 || at >= len(entries) || ranked.Rank < 1 || len(ranked.ID) != 1 {
			continue
		}
		standing := &comparison.Standings[entries[at].index]
		standing.Rank, standing.Reason = ranked.Rank, strings.TrimSpace(ranked.Reason)
		if best == 0 || ranked.Rank < best {
			best, comparison.Winner = ranked.Rank, standing.TaskID
		}
	}
	if best == 0 {
		comparison.JudgeNote = "the judge ranked none of the contenders"
		return
	}
	comparison.Summary = strings.TrimSpace(answer.Summary)
}

// letter names the i-th attempt; a race has at most maxContenders of them.
func letter(i int) string { return "ABCD"[i : i+1] }

func parseJudge(text string) (judgeAnswer, bool) {
	// A ranking of nobody is still the judge's answer, and is said to be that (rank).
	return readAnswer(text, func(answer judgeAnswer) bool { return answer.Ranking != nil })
}

// ask runs one turn that belongs to no task — a judge, a lead — and waits for it. It takes a slot
// like any other turn (TASK-007), and ends when ctx does.
func (r *Runner) ask(ctx context.Context, turn Turn) (Outcome, error) {
	model := turn.Provider + "/" + turn.Model
	if err := r.slots.acquire(ctx, model); err != nil {
		return Outcome{}, err
	}
	defer r.slots.release(model)

	// Bounded from the slot on, as any turn is (Runner.turn).
	ctx, cancel := context.WithTimeout(ctx, r.turnLimit)
	defer cancel()

	// It reads the repository it is started in, and is handed that repository's map (TASK-037).
	done := r.equip(ctx, turn.WorkDir, turn.WorkDir, &turn)
	defer done()

	runID := uuid.NewString()
	unhook := context.AfterFunc(ctx, func() { r.engine.Stop(runID) })
	defer unhook()
	return r.engine.Turn(ctx, runID, turn)
}
