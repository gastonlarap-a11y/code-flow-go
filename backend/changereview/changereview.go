// Package changereview is the AI's review of local changes (24-user-story.md): the uncommitted
// tree, or everything a branch contributes over a base, and an agent's worktree pointed at the same
// orchestration (AGT-025). A person may attach the user story the change was written for; it is
// read, handed to the model as context, and kept nowhere (STORY-004).
package changereview

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/gastonlarap-a11y/code-flow/backend/activity"
	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/platform"
	"github.com/gastonlarap-a11y/code-flow/backend/providers"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
	"github.com/gastonlarap-a11y/code-flow/backend/shared/sentinel"
	"github.com/gastonlarap-a11y/code-flow/backend/userstory"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

// Reviewer is what this feature asks of the AI layer.
type Reviewer interface {
	AnalyzeChanges(ctx context.Context, runID string, request ai.AnalyzeRequest) (ai.Result, error)
}

// Activity files a finished review in the project's history.
type Activity interface {
	RecordJob(ctx context.Context, job activity.NewJob) (activity.JobEntry, error)
}

// Workspaces finds the project under review.
type Workspaces interface {
	GetProject(ctx context.Context, id string) (workspaces.Project, error)
}

// Prompts is the workspace configuration a review runs under: the same three reads the
// pull-request pipeline makes.
type Prompts interface {
	GetWorkspacePrompt(ctx context.Context, workspaceID, kind string) (string, error)
	// ReviewContextsForPrompt is the contexts as a review reads them (REVIEW-056).
	// projectID leaves out a context limited to another project (REVIEW-057).
	ReviewContextsForPrompt(ctx context.Context, workspaceID, projectID string) ([]workspaces.ReviewContext, error)
	ListMCPs(ctx context.Context, workspaceID string) ([]workspaces.MCP, error)
}

// Stories reads the user story a person attached (STORY-001, STORY-002).
type Stories interface {
	Read(ctx context.Context, rawURL string) (*userstory.Story, error)
}

// Deps is what this feature needs from the composition root.
type Deps struct {
	Workspaces Workspaces
	Prompts    Prompts
	AI         Reviewer
	Activity   Activity
	Stories    Stories
	Paths      platform.Paths
}

// ReviewRequest is what the panel asks for.
type ReviewRequest struct {
	ProjectID string
	// JobID doubles as the run id, so the job row the renderer already created shows this run's live
	// output and its stop button with no second id to plumb (AI-051).
	JobID   string
	Branch  string
	Scope   string
	BaseRef string
	Agent   *ai.AgentOverride
	// StoryURL is the user story the person attached; blank for none (STORY-004).
	StoryURL string
	// Worktree is the checkout of an agent's branch, when that is what is reviewed rather than the
	// project's own (AGT-025). Never read from the wire: only ReviewWorktree sets it.
	Worktree string
}

// ReviewChanges reviews a project's local changes over the scope the panel chose (STORY-005).
func (d Deps) ReviewChanges(ctx context.Context, request ReviewRequest) (string, error) {
	project, err := d.Workspaces.GetProject(ctx, request.ProjectID)
	if err != nil {
		return "", err
	}
	return d.analyze(ctx, project, request)
}

// ReviewWorktree reviews what an agent did in its worktree over target (AGT-025): the analysis of
// local changes, pointed at another checkout of the same project.
//
// No history row is written: the answer belongs to the worktree being looked at, and filed under
// the project it would stand in for the last analysis of the project's own changes.
func (d Deps) ReviewWorktree(ctx context.Context, projectID, jobID, branch, target, worktree, storyURL string) (string, error) {
	project, err := d.Workspaces.GetProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	return d.analyze(ctx, project, ReviewRequest{
		ProjectID: projectID,
		JobID:     jobID,
		Branch:    branch,
		Scope:     ai.ScopeBranch,
		BaseRef:   target,
		Worktree:  worktree,
		StoryURL:  storyURL,
	})
}

// ReviewError is how a review's refusal leaves the process: its sentinel at position 0.
func ReviewError(err error) error {
	if err == nil {
		return nil
	}
	return reviewSentinels(err)
}

// diffFor is the "which diff" choice (STORY-005, GIT-039), already reshaped for a prompt, and the
// changed files the answer's findings are held against (REVIEW-041).
func (d Deps) diffFor(ctx context.Context, repoPath string, request ReviewRequest) (string, findings.Sources, error) {
	var files []git.FileDiff
	var err error

	switch {
	case request.Worktree != "":
		// Wider than a branch's contribution: an agent that has not committed yet did the work all
		// the same (AGT-023).
		files, err = git.WorktreeChanges(ctx, request.Worktree, request.BaseRef)
	case request.Scope == ai.ScopeBranch:
		files, err = git.BranchContribution(ctx, repoPath, request.BaseRef)
	default:
		files, err = git.WorkingDiff(ctx, repoPath)
	}
	if err != nil {
		return "", nil, err
	}

	diff, _ := git.ShapeForPrompt(files, git.PromptBudgetChars, nil)
	return diff, review.GroundingSources(files), nil
}

// analyze is `AI-024`'s body, handed a scope (AI-051).
//
// One job-history row on completion, unless the run was cancelled — the person who stopped it did
// not ask for a record of having done so. A refusal for an empty tree writes no row either
// (`XLANG-015`), and neither does the review of an agent's worktree (AGT-025).
func (d Deps) analyze(
	ctx context.Context,
	project workspaces.Project,
	request ReviewRequest,
) (string, error) {
	diff, sources, err := d.diffFor(ctx, project.LocalPath, request)
	if err != nil {
		return "", err
	}
	// Refused here as well as in the AI layer, so an empty tree answers before the story is read:
	// an attached story is no reason to go to the network for a review that cannot run.
	if strings.TrimSpace(diff) == "" {
		return "", ai.ErrNothingToAnalyze
	}

	// The engine reads the files it is asked about where they are as the diff describes them.
	workingDir, filed := project.LocalPath, true
	if request.Worktree != "" {
		workingDir, filed = request.Worktree, false
	}

	briefing, err := d.storyBriefing(ctx, request.StoryURL)
	if err != nil {
		if filed {
			d.fileJob(ctx, request, project.ID, "error", nil, err)
		}
		return "", err
	}

	config, err := d.reviewConfig(ctx, project)
	if err != nil {
		return "", err
	}

	result, err := d.AI.AnalyzeChanges(ctx, request.JobID, ai.AnalyzeRequest{
		Contexts:   contextsWithAgent(config.Contexts, request.Agent),
		Diff:       diff,
		Scope:      request.Scope,
		BaseRef:    request.BaseRef,
		WorkingDir: workingDir,
		Template:   config.Template,
		Sources:    sources,
		MCPConfig:  config.MCPConfig,
		Agent:      request.Agent,
		Briefing:   briefing,
	})
	if err != nil {
		if filed && !isCancelled(err) && !errors.Is(err, ai.ErrNothingToAnalyze) {
			d.fileJob(ctx, request, project.ID, "error", nil, err)
		}
		return "", err
	}

	text := result.Text
	if filed {
		d.fileJob(ctx, request, project.ID, "done", &text, nil)
	}
	return text, nil
}

// errNoStoryReader is a story attached to a review in a build that cannot read one.
var errNoStoryReader = errors.New("user story: this build cannot read one")

// storyBriefing reads the attached story into the section the model is handed (STORY-004). A story
// that cannot be read fails the review before the model runs: it was attached on purpose, and a
// review that silently went ahead without it would read as one that had considered it.
func (d Deps) storyBriefing(ctx context.Context, storyURL string) ([]ai.BriefingSection, error) {
	if strings.TrimSpace(storyURL) == "" {
		return nil, nil
	}
	if d.Stories == nil {
		return nil, errNoStoryReader
	}
	story, err := d.Stories.Read(ctx, storyURL)
	if err != nil || story == nil {
		return nil, err
	}
	return []ai.BriefingSection{ai.StorySection(story.URL, story.Text)}, nil
}

// reviewConfiguration is what a workspace says a review should run with.
type reviewConfiguration struct {
	Template  string
	Contexts  []ai.ReviewContext
	MCPConfig string
}

// reviewConfig reads the workspace's analysis methodology, its enabled contexts and its MCP
// servers. A blank methodology means the built-in one, not an empty prompt. project is the one
// under review: its contexts and the workspace's take part (REVIEW-057).
func (d Deps) reviewConfig(ctx context.Context, project workspaces.Project) (reviewConfiguration, error) {
	workspaceID := project.WorkspaceID
	if d.Prompts == nil || workspaceID == "" {
		return reviewConfiguration{}, nil
	}

	template, err := d.Prompts.GetWorkspacePrompt(ctx, workspaceID, "analyze_template")
	if err != nil {
		return reviewConfiguration{}, err
	}
	stored, err := d.Prompts.ReviewContextsForPrompt(ctx, workspaceID, project.ID)
	if err != nil {
		return reviewConfiguration{}, err
	}
	mcps, err := d.Prompts.ListMCPs(ctx, workspaceID)
	if err != nil {
		return reviewConfiguration{}, err
	}

	contexts := make([]ai.ReviewContext, 0, len(stored))
	for _, context := range stored {
		if context.Enabled {
			contexts = append(contexts, ai.ReviewContext{Name: context.Name, Content: context.Content})
		}
	}
	return reviewConfiguration{
		Template: template,
		Contexts: contexts,
		// Blank when no server is enabled, which is what leaves the flag off the engine's command
		// line entirely — the same file the pull-request review writes, from the same code.
		MCPConfig: workspaces.WriteMCPConfig(d.Paths.WorkspaceMCPConfig(workspaceID), mcps),
	}, nil
}

// fileJob records a finished review in the project's history (AI-051).
func (d Deps) fileJob(
	ctx context.Context,
	request ReviewRequest,
	projectID, status string,
	result *string,
	failure error,
) {
	if d.Activity == nil {
		return
	}

	job := activity.NewJob{
		ID:        reviewID(request.JobID),
		ProjectID: projectID,
		Kind:      "analyze",
		Label:     request.Branch,
		Status:    status,
		Result:    result,
		Meta: fmt.Sprintf(`{"branch":%s,"scope":%s,"story":%s}`,
			jsonText(request.Branch), jsonText(request.Scope), jsonText(strings.TrimSpace(request.StoryURL))),
	}
	if failure != nil {
		message := failure.Error()
		job.Error = &message
	}
	// Best-effort: a history write that fails must not turn a good review into a reported failure.
	_, _ = d.Activity.RecordJob(ctx, job)
}

// reviewID keys the row by the job it was run under, so the row and the Activity entry beside it
// name the same run. A blank job id gets one of its own rather than colliding on the empty string.
func reviewID(jobID string) string {
	if strings.TrimSpace(jobID) == "" {
		return uuid.NewString()
	}
	return jobID
}

func jsonText(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return `""`
	}
	return string(encoded)
}

// contextsWithAgent puts an agent's own instructions first when there is one: they are what the
// person driving this run asked for, and a standing project rule should not outrank them.
func contextsWithAgent(contexts []ai.ReviewContext, agent *ai.AgentOverride) []ai.ReviewContext {
	if agent == nil || strings.TrimSpace(agent.Prompt) == "" {
		return contexts
	}
	return append([]ai.ReviewContext{{Name: "Agent", Content: agent.Prompt}}, contexts...)
}

// isCancelled reports a run the user stopped.
func isCancelled(err error) bool {
	return err != nil && strings.Contains(err.Error(), "RUN_CANCELLED::")
}

// reviewSentinels puts a review's refusal at position 0, and only there (XLANG-015).
//
// Applied at the command boundary and never at the throw site: inside the process these are typed
// errors that `errors.Is` matches, and it is only on the way out that the renderer needs a prefix it
// can test with `startsWith`.
func reviewSentinels(err error) error {
	if errors.Is(err, ai.ErrNothingToAnalyze) {
		return errors.New(sentinel.NothingToAnalyze + err.Error()) //nolint:staticcheck // ST1005: VERBATIM sentinel
	}
	// A story on a board whose PAT was refused says so the way every Azure call does.
	var azure *providers.AzureError
	if errors.As(err, &azure) && azure.Unauthorized {
		return errors.New(sentinel.CredentialRefused + err.Error()) //nolint:staticcheck // ST1005: VERBATIM sentinel
	}
	return err
}
