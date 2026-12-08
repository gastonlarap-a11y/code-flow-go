package changereview_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/activity"
	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
	"github.com/gastonlarap-a11y/code-flow/backend/changereview"
	"github.com/gastonlarap-a11y/code-flow/backend/platform"
	"github.com/gastonlarap-a11y/code-flow/backend/providers"
	"github.com/gastonlarap-a11y/code-flow/backend/userstory"
	"github.com/gastonlarap-a11y/code-flow/backend/workspaces"
)

type fakeWorkspaces struct{ project workspaces.Project }

func (f fakeWorkspaces) GetProject(_ context.Context, id string) (workspaces.Project, error) {
	if f.project.ID != id {
		return workspaces.Project{}, errors.New("no such project")
	}
	return f.project, nil
}

type fakeReviewer struct {
	analyzed *ai.AnalyzeRequest
	answer   string
	err      error
}

// It mirrors the real operation's one guard: an empty diff is refused before the model is invoked
// (`AI-024`).
func (f *fakeReviewer) AnalyzeChanges(_ context.Context, _ string, request ai.AnalyzeRequest) (ai.Result, error) {
	f.analyzed = &request
	if strings.TrimSpace(request.Diff) == "" {
		return ai.Result{}, ai.ErrNothingToAnalyze
	}
	return ai.Result{Text: f.answer}, f.err
}

type fakeActivity struct{ jobs []activity.NewJob }

func (f *fakeActivity) RecordJob(_ context.Context, job activity.NewJob) (activity.JobEntry, error) {
	f.jobs = append(f.jobs, job)
	return activity.JobEntry{ID: job.ID}, nil
}

type fakeStories struct {
	asked []string
	story *userstory.Story
	err   error
}

func (f *fakeStories) Read(_ context.Context, rawURL string) (*userstory.Story, error) {
	f.asked = append(f.asked, rawURL)
	return f.story, f.err
}

// reviewRepo builds a repository whose branch has one commit and one uncommitted change, so the two
// scopes have visibly different answers.
func reviewRepo(t *testing.T) string {
	t.Helper()
	path := t.TempDir()

	run := func(args ...string) {
		t.Helper()
		command := exec.CommandContext(t.Context(), "git", append([]string{"-C", path}, args...)...)
		command.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := command.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	write := func(name, content string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(path, name), []byte(content), 0o600))
	}

	run("init", "-b", "main")
	write("app.go", "package main\n\nfunc Greet() string {\n\treturn \"hola\"\n}\n")
	run("add", ".")
	run("commit", "-m", "first")

	run("checkout", "-b", "feature/1234-exportar")
	// Committed on the branch: only the branch scope sees this.
	write("exportar.go", "package main\n\nfunc Exportar() string {\n\treturn \"pdf\"\n}\n")
	run("add", ".")
	run("commit", "-m", "exportar")

	// Uncommitted: both scopes see this.
	write("app.go", "package main\n\nfunc Greet() string {\n\treturn \"HOLA\"\n}\n")
	return path
}

type fixture struct {
	deps     changereview.Deps
	reviewer *fakeReviewer
	activity *fakeActivity
	stories  *fakeStories
	repo     string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()

	repo := reviewRepo(t)
	reviewer := &fakeReviewer{answer: "# La revisión\n"}
	jobs := &fakeActivity{}
	stories := &fakeStories{story: &userstory.Story{
		URL: "https://example.com/hu/42", Title: "Exportar", Text: "Como usuario quiero exportar la factura.",
	}}

	return &fixture{
		reviewer: reviewer,
		activity: jobs,
		stories:  stories,
		repo:     repo,
		deps: changereview.Deps{
			Workspaces: fakeWorkspaces{project: workspaces.Project{ID: "p1", WorkspaceID: "w1", LocalPath: repo}},
			AI:         reviewer,
			Activity:   jobs,
			Stories:    stories,
			Paths:      platform.NewPaths(t.TempDir()),
		},
	}
}

func (f *fixture) review(ctx context.Context, scope, storyURL string) (string, error) {
	return f.deps.ReviewChanges(ctx, changereview.ReviewRequest{
		ProjectID: "p1", JobID: "job-1", Branch: "feature/1234-exportar",
		Scope: scope, BaseRef: "main", StoryURL: storyURL,
	})
}

// ---- which diff --------------------------------------------------------------------------------

func TestTheWorkingScopeSeesOnlyWhatIsNotCommitted(t *testing.T) {
	f := newFixture(t)

	_, err := f.review(t.Context(), ai.ScopeWorking, "")
	require.NoError(t, err)
	require.NotNil(t, f.reviewer.analyzed)

	diff := f.reviewer.analyzed.Diff
	assert.Contains(t, diff, "app.go", "the uncommitted change is there")
	assert.NotContains(t, diff, "exportar.go", "the branch's earlier commit is not")
}

// `GIT-039`: the branch's whole contribution is **one** comparison, not two diffs added together.
func TestTheBranchScopeSeesTheWholeContributionOnlyOnce(t *testing.T) {
	f := newFixture(t)

	_, err := f.review(t.Context(), ai.ScopeBranch, "")
	require.NoError(t, err)

	diff := f.reviewer.analyzed.Diff
	assert.Contains(t, diff, "exportar.go", "what the branch committed")
	assert.Contains(t, diff, "app.go", "and what it has not committed yet")
	// A model handed the same file twice reports the same finding twice.
	assert.Equal(t, 1, strings.Count(diff, "--- app.go "), "one entry per file")
	assert.Equal(t, 1, strings.Count(diff, "--- exportar.go "))
	assert.Equal(t, "main", f.reviewer.analyzed.BaseRef)
}

func TestAnUntrackedFileIsPartOfTheBranchContribution(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.repo, "nuevo.go"), []byte("package main\n\nvar Nuevo = 1\n"), 0o600))

	_, err := f.review(t.Context(), ai.ScopeBranch, "")
	require.NoError(t, err)
	assert.Contains(t, f.reviewer.analyzed.Diff, "nuevo.go")
}

// AGT-025: an agent's worktree is reviewed whole — what it committed and what it has not — where
// it is, and its answer is not filed as the project's last analysis.
func TestAWorktreeIsReviewedWholeAndLeavesNoHistory(t *testing.T) {
	f := newFixture(t)
	worktree := f.repo

	text, err := f.deps.ReviewWorktree(t.Context(), "p1", "run-1", "feature/1234-exportar", "main", worktree, "")
	require.NoError(t, err)
	assert.Equal(t, "# La revisión\n", text)

	request := f.reviewer.analyzed
	assert.Contains(t, request.Diff, "exportar.go", "what the agent committed")
	assert.Contains(t, request.Diff, "HOLA", "and what it has not yet")
	assert.Equal(t, worktree, request.WorkingDir)
	assert.Equal(t, ai.ScopeBranch, request.Scope)
	assert.NotEmpty(t, request.Sources)
	assert.Empty(t, request.Briefing, "no story was attached")
	assert.Empty(t, f.activity.jobs)

	f.reviewer.err = errors.New("the engine failed")
	_, err = f.deps.ReviewWorktree(t.Context(), "p1", "run-2", "feature/1234-exportar", "main", worktree, "")
	require.Error(t, err)
	assert.Empty(t, f.activity.jobs, "a failure leaves none either")
}

// ---- the user story ----------------------------------------------------------------------------

// STORY-004: an attached story reaches the model as a briefing section, and only when attached.
func TestAnAttachedStoryReachesTheModel(t *testing.T) {
	f := newFixture(t)

	_, err := f.review(t.Context(), ai.ScopeBranch, "https://example.com/hu/42")
	require.NoError(t, err)

	assert.Equal(t, []string{"https://example.com/hu/42"}, f.stories.asked)
	require.Len(t, f.reviewer.analyzed.Briefing, 1)
	section := f.reviewer.analyzed.Briefing[0]
	assert.Equal(t, "USER STORY:", section.Heading)
	assert.Contains(t, section.Purpose, "https://example.com/hu/42")
	assert.Equal(t, "Como usuario quiero exportar la factura.", section.Body)

	require.Len(t, f.activity.jobs, 1)
	assert.Contains(t, f.activity.jobs[0].Meta, `"story":"https://example.com/hu/42"`)
}

func TestNoStoryIsReadWhenNoneIsAttached(t *testing.T) {
	f := newFixture(t)

	_, err := f.review(t.Context(), ai.ScopeWorking, "  ")
	require.NoError(t, err)
	assert.Empty(t, f.stories.asked)
	assert.Empty(t, f.reviewer.analyzed.Briefing)
}

func TestAnAgentsWorkCarriesItsStoryToo(t *testing.T) {
	f := newFixture(t)

	_, err := f.deps.ReviewWorktree(t.Context(), "p1", "run-1", "feature/1234-exportar", "main", f.repo, "https://example.com/hu/42")
	require.NoError(t, err)
	require.Len(t, f.reviewer.analyzed.Briefing, 1)
}

// A story that cannot be read fails the review before the model runs, and the failure is filed.
func TestAStoryThatCannotBeReadStopsTheReviewBeforeTheModel(t *testing.T) {
	f := newFixture(t)
	f.stories.story, f.stories.err = nil, errors.New("user story: reading https://example.com/hu/42: the server answered 404 Not Found")

	_, err := f.review(t.Context(), ai.ScopeWorking, "https://example.com/hu/42")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "404 Not Found")
	assert.Nil(t, f.reviewer.analyzed, "the model never ran")

	require.Len(t, f.activity.jobs, 1)
	assert.Equal(t, "error", f.activity.jobs[0].Status)
}

// An empty tree answers before the story is read: an attached story is no reason to go to the
// network for a review that cannot run.
func TestAnEmptyTreeIsRefusedBeforeTheStoryIsRead(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, os.WriteFile(filepath.Join(f.repo, "app.go"),
		[]byte("package main\n\nfunc Greet() string {\n\treturn \"hola\"\n}\n"), 0o600))

	_, err := f.review(t.Context(), ai.ScopeWorking, "https://example.com/hu/42")
	require.ErrorIs(t, err, ai.ErrNothingToAnalyze)
	assert.Empty(t, f.stories.asked)
	assert.Empty(t, f.activity.jobs, "XLANG-015: a refusal for an empty tree is not filed")
}

// ---- what the run leaves behind ------------------------------------------------------------------

func TestACancelledReviewLeavesNothingBehind(t *testing.T) {
	f := newFixture(t)
	f.reviewer.err = errors.New("RUN_CANCELLED:: el usuario paró la ejecución")

	_, err := f.review(t.Context(), ai.ScopeBranch, "")
	require.Error(t, err)
	assert.Empty(t, f.activity.jobs)
}

func TestAFailedReviewIsFiledAsOne(t *testing.T) {
	f := newFixture(t)
	f.reviewer.err = errors.New("the engine exploded")

	_, err := f.review(t.Context(), ai.ScopeWorking, "")
	require.Error(t, err)

	require.Len(t, f.activity.jobs, 1)
	assert.Equal(t, "error", f.activity.jobs[0].Status)
	assert.Equal(t, "analyze", f.activity.jobs[0].Kind)
	require.NotNil(t, f.activity.jobs[0].Error)
	assert.Contains(t, *f.activity.jobs[0].Error, "exploded")
}

// ---- the command -------------------------------------------------------------------------------

func registryFor(t *testing.T, deps changereview.Deps) *bridge.Registry {
	t.Helper()
	registry := bridge.NewRegistry()
	changereview.Register(registry, deps)
	registry.Seal()
	return registry
}

func invoke(t *testing.T, registry *bridge.Registry, method string, params map[string]any) (any, error) {
	t.Helper()
	handler, found := registry.Lookup(method)
	require.True(t, found, "%s is not registered", method)
	encoded, err := json.Marshal(params)
	require.NoError(t, err)
	return handler(t.Context(), bridge.NewParams(encoded))
}

func TestReviewChangesReadsItsParametersAndTheStory(t *testing.T) {
	f := newFixture(t)
	registry := registryFor(t, f.deps)

	text, err := invoke(t, registry, "review_changes", map[string]any{
		"projectId": "p1", "jobId": "j1", "branch": "feature/1234-exportar", "scope": "branch",
		"baseRef": "main", "storyUrl": "https://example.com/hu/42",
	})
	require.NoError(t, err)
	assert.Equal(t, "# La revisión\n", text)
	assert.Equal(t, []string{"https://example.com/hu/42"}, f.stories.asked)
}

func TestReviewChangesWithAMissingParameterSaysWhichOne(t *testing.T) {
	registry := registryFor(t, changereview.Deps{Workspaces: fakeWorkspaces{}})

	_, err := invoke(t, registry, "review_changes", map[string]any{
		"projectId": "p1", "jobId": "j1", "branch": "feature/x",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "scope")
}

func TestAReviewsRefusalLeavesWithItsSentinelFirst(t *testing.T) {
	require.NoError(t, changereview.ReviewError(nil))

	refused := changereview.ReviewError(fmt.Errorf("reviewing: %w", ai.ErrNothingToAnalyze))
	assert.True(t, strings.HasPrefix(refused.Error(), "NOTHING_TO_ANALYZE: "), refused.Error())

	unauthorized := changereview.ReviewError(fmt.Errorf("user story: %w", &providers.AzureError{Status: 401, Unauthorized: true}))
	assert.True(t, strings.HasPrefix(unauthorized.Error(), "CREDENTIAL_REFUSED: "), unauthorized.Error())
}
