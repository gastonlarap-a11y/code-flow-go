package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gastonlarap-a11y/coraflow/backend/activity"
	"github.com/gastonlarap-a11y/coraflow/backend/agentcli"
	"github.com/gastonlarap-a11y/coraflow/backend/agenttasks"
	"github.com/gastonlarap-a11y/coraflow/backend/agentwork"
	"github.com/gastonlarap-a11y/coraflow/backend/ai"
	"github.com/gastonlarap-a11y/coraflow/backend/apiclient"
	"github.com/gastonlarap-a11y/coraflow/backend/archify"
	"github.com/gastonlarap-a11y/coraflow/backend/bridge"
	"github.com/gastonlarap-a11y/coraflow/backend/changereview"
	"github.com/gastonlarap-a11y/coraflow/backend/codemap"
	"github.com/gastonlarap-a11y/coraflow/backend/dbbrowse"
	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
	"github.com/gastonlarap-a11y/coraflow/backend/diagram"
	"github.com/gastonlarap-a11y/coraflow/backend/files"
	"github.com/gastonlarap-a11y/coraflow/backend/git"
	"github.com/gastonlarap-a11y/coraflow/backend/irisodbc"
	"github.com/gastonlarap-a11y/coraflow/backend/platform"
	"github.com/gastonlarap-a11y/coraflow/backend/providers"
	"github.com/gastonlarap-a11y/coraflow/backend/repomap"
	"github.com/gastonlarap-a11y/coraflow/backend/requirements"
	"github.com/gastonlarap-a11y/coraflow/backend/review"
	"github.com/gastonlarap-a11y/coraflow/backend/security"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/proc"
	"github.com/gastonlarap-a11y/coraflow/backend/shared/safego"
	"github.com/gastonlarap-a11y/coraflow/backend/storage"
	"github.com/gastonlarap-a11y/coraflow/backend/terminal"
	"github.com/gastonlarap-a11y/coraflow/backend/update"
	"github.com/gastonlarap-a11y/coraflow/backend/usage"
	"github.com/gastonlarap-a11y/coraflow/backend/userstory"
	"github.com/gastonlarap-a11y/coraflow/backend/workspaceconfig"
	"github.com/gastonlarap-a11y/coraflow/backend/workspaces"
)

// Deps is everything the feature packages need from the composition root.
//
// It grows one field per phase — the database, the shared HTTP client, the credential store, the
// registries that own an application-lifetime context — and each feature takes only the slice of
// it that it declares in its own Deps struct. main builds this once; nothing else constructs one
// except the contract test.
type Deps struct {
	Paths   platform.Paths
	Emitter bridge.Emitter

	// Version is the running build, stamped into main by the linker. It reaches exactly one
	// feature — the updater, which answers it to the renderer and compares it against the feed —
	// and travels as a value rather than being read from a package variable so a test can ask what
	// a 2.7.1 or a 3.0.1 install would decide.
	Version string

	// DB is nil until the storage stage has run, and stays nil when it failed. Features that need
	// it take it from here; a nil one means the window opens and those commands report the
	// start-up failure rather than panicking (BOOT-032).
	DB *storage.DB

	// Credentials is always present: the OS credential store needs no start-up stage, and it must
	// keep working even when the database did not open — "reconnect your account" is one of the
	// few useful things a broken install can still offer.
	Credentials *security.Store

	// Opener hands a path to the operating system. Nil in a headless test, where "open this in
	// Finder" has nowhere to go.
	Opener files.Opener

	// Watchers owns the filesystem watches and Terminals the running shells. Both may be nil, and
	// then BuildRegistry makes its own: constructing either starts nothing, so the commands are
	// always registered and answer. What main passes its own for is shutdown — it is the only
	// caller that has to stop them again.
	Watchers  *files.WatcherRegistry
	Terminals *terminal.Registry

	// AIRuns owns the AI operations in flight. Same rule as the two above: nil builds one, and
	// main passes its own because shutdown has to stop them.
	AIRuns *ai.RunRegistry
}

// turnSnapshotTimeout bounds one snapshot: it hashes what changed since HEAD, and a checkout where
// that takes longer than this is one whose next turn would find the last still running.
const turnSnapshotTimeout = 2 * time.Minute

// snapshotTurn records the checkout a console sits in as its agent begins a turn (AGT-027).
//
// Its own context: the turn belongs to no command's call. The error is dropped on purpose — a
// console in a folder that is no repository has nothing to snapshot, and for any other failure
// the cost is one turn missing from a list, which is not a reason to disturb the agent or the
// person: there is nobody at this point to tell.
func snapshotTurn(cwd string) {
	ctx, cancel := context.WithTimeout(context.Background(), turnSnapshotTimeout)
	defer cancel()
	_, _ = git.SnapshotTurn(ctx, cwd)
}

// gitCheckpointer lets a repo-wide replace take the same snapshot an AI run does.
//
// An adapter rather than a shared interface in the git package: `files` declares the one method it
// needs (that is this repository's rule for interfaces), and git exposes a plain function. This is
// the seam between them, and it lives in the composition root because that is the only place that
// knows both.
type gitCheckpointer struct{}

func (gitCheckpointer) CreateCheckpoint(ctx context.Context, repo, kind string) (string, error) {
	return git.CreateCheckpoint(ctx, repo, kind)
}

// gitConflicts lets the AI conflict resolver read the three sides from the index. Same seam, same
// reason: `ai` declares the one question it asks, git exposes a plain function.
type gitConflicts struct{}

func (gitConflicts) ConflictVersions(ctx context.Context, repo, relPath string) (string, string, string, error) {
	versions, err := git.ConflictVersionsFor(ctx, repo, relPath)
	if err != nil {
		return "", "", "", err
	}
	return versions.Base, versions.Ours, versions.Theirs, nil
}

// gitBranches compares two branches, for drafting a pull request description.
//
// The comparison is reshaped for a prompt before it leaves here (`GIT-031`): trimmed to what sits
// around each change, with what was excluded or omitted named. A model drafting a description from
// a flattened diff cut at a fixed length describes the first files and nothing from the rest.
// gitFixWorktrees is the place apart a fix is made in (AI-062): the agents view's own worktrees,
// so one made here is listed, compared and merged there like any other.
type gitFixWorktrees struct{ root string }

func (w gitFixWorktrees) Open(ctx context.Context, repo, name, base string) (string, string, error) {
	worktree, err := git.AddWorktree(ctx, repo, w.root, name, base)
	if err != nil {
		return "", "", err
	}
	return worktree.Path, worktree.Branch, nil
}

func (gitFixWorktrees) Commit(ctx context.Context, path, message string) (bool, error) {
	return git.CommitWorktree(ctx, path, message)
}

func (w gitFixWorktrees) Discard(ctx context.Context, repo, path string) error {
	return git.RemoveWorktree(ctx, repo, w.root, path, true, true)
}

type gitBranches struct{}

func (gitBranches) BranchDiff(ctx context.Context, repo, source, target string) (string, error) {
	diff, err := git.BranchDiff(ctx, repo, source, target)
	if err != nil {
		return "", err
	}
	return git.RenderTextForPrompt(diff, git.PromptBudgetChars), nil
}

func (gitBranches) BranchSubjects(ctx context.Context, repo, source, target string) ([]string, error) {
	return git.BranchSubjects(ctx, repo, source, target)
}

func (gitBranches) PullRequestTemplate(repo string) (string, error) {
	return git.PullRequestTemplate(repo)
}

// ShapeForPrompt reshapes a diff the renderer sent as text (GIT-031): every file stays, each cut on
// a line boundary, with a note saying what was left out.
func (gitBranches) ShapeForPrompt(diff string, budgetChars int) string {
	return git.RenderTextForPrompt(diff, budgetChars)
}

// aiCheckpoints protects a working tree around an AI run that can write to it.
type aiCheckpoints struct{}

func (aiCheckpoints) CreateCheckpoint(ctx context.Context, repo, kind string) (string, error) {
	return git.CreateCheckpoint(ctx, repo, kind)
}

func (aiCheckpoints) RemoveCheckpointIfUnchanged(ctx context.Context, repo, id string) (bool, error) {
	return git.RemoveCheckpointIfUnchanged(ctx, repo, id)
}

// chatTurns adapts the activity store to the one row the AI package writes.
//
// It exists because `ai` declares the two questions it asks — record this turn, who answered the
// last one — while the store owns the table. The conversion is the seam, and it lives here because
// this is the only place that knows both.
type chatTurns struct{ store *activity.Store }

func (c chatTurns) RecordTurn(ctx context.Context, turn ai.NewTurn) (string, error) {
	stored, err := c.store.RecordTurn(ctx, activity.NewTurn{
		ProjectID:       turn.ProjectID,
		SessionID:       turn.SessionID,
		EngineSessionID: turn.EngineSessionID,
		Question:        turn.Question,
		Answer:          turn.Answer,
		Trace:           turn.Trace,
		ResponseTimeMs:  turn.ResponseTimeMs,
		IsError:         turn.IsError,
		Provider:        turn.Provider,
		Model:           turn.Model,
		EngineVersion:   turn.EngineVersion,
	})
	if err != nil {
		return "", err
	}
	return stored.CreatedAt, nil
}

func (c chatTurns) LastTurnProvider(ctx context.Context, projectID, conversationID string) (*string, error) {
	return c.store.LastTurnProvider(ctx, projectID, conversationID)
}

// projectPaths resolves a project id to the repository it names.
// currentExecutable is this binary's resolved path, "" when the OS cannot say — in which case an AI
// run simply goes without the code map's tools.
func currentExecutable() string {
	path, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

type projectPaths struct{ store *workspaces.Store }

func (p projectPaths) ProjectPath(ctx context.Context, projectID string) (string, error) {
	project, err := p.store.GetProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	return project.LocalPath, nil
}

// ProjectPrompt reads a prompt of the workspace the project belongs to.
func (p projectPaths) ProjectPrompt(ctx context.Context, projectID, kind string) (string, error) {
	project, err := p.store.GetProject(ctx, projectID)
	if err != nil {
		return "", err
	}
	return p.store.GetWorkspacePrompt(ctx, project.WorkspaceID, kind)
}

// aiCatalogue is what Settings asks about a provider: its models and whether it can be used
// (AI-008). It knows how to tell that Antigravity signed in on this machine, which is what a Mac
// with the CLI installed and never opened lacks; a home that cannot be resolved tells it nothing.
func aiCatalogue(client *http.Client, secrets ai.SecretReader) ai.Catalogue {
	catalogue := ai.NewCatalogue(client, secrets)
	home, err := os.UserHomeDir()
	if err != nil {
		return catalogue
	}
	return catalogue.WithSession("gemini", func() bool { return usage.AntigravitySignedIn(home) })
}

// workspaceConfigDeps is what exporting and importing a workspace's configuration works with
// (WS-014). A home that cannot be resolved leaves `~` as written: such a file's folders are then
// refused as paths that are not full ones, which says what is wrong.
func workspaceConfigDeps(store *workspaces.Store, tasks *agenttasks.Store, paths platform.Paths) workspaceconfig.Deps {
	home, _ := os.UserHomeDir() // unknown home: see above
	skills := workspaces.SkillDeps{Store: store, Paths: paths}
	return workspaceconfig.Deps{
		Workspaces: store,
		Pipelines:  tasks,
		Home:       home,
		ImportSkill: func(ctx context.Context, workspaceID, folder string) (workspaces.Skill, error) {
			return workspaces.ImportSkill(ctx, skills, workspaceID, folder)
		},
	}
}

/*
newUsageService builds the indicator's one service (USAGE-001).

Its two readable sources are the agent CLIs' own transcripts, which live under the user's home and
not under the app's directory — so the home is resolved here rather than taken from `platform.Paths`,
whose base is `~/CoraFlow`. A home that cannot be resolved leaves the reader with no sources, and the
indicator reports every provider as unmeasured instead of failing a start-up over a panel.

The database is passed as it is: nil when storage failed, which costs the learned ceilings and the
activity counts and nothing else.
*/
func newUsageService(deps Deps, activeProvider func(context.Context) string) *usage.Service {
	home, err := os.UserHomeDir()
	sources := []usage.Source{}
	if err == nil {
		sources = append(sources, usage.ClaudeSource(home), usage.CodexSource(home))
	}

	service := usage.Deps{
		Reader:         usage.NewReader(sources...),
		DataDir:        deps.Paths.Base(),
		ActiveProvider: activeProvider,
		// Only composition wires the subprocess probes, because nothing that runs in a test should
		// grow a child process by accident (USAGE-011, USAGE-005). Antigravity is here even though
		// it keeps no readable transcript: its CLI reports the limits it cannot log.
		Limits: map[string]usage.LimitsReader{
			"claude": usage.NewLimitsProbe(""),
			// Asked only when it has a session under this home: without one it opens a sign-in.
			"gemini": usage.NewAntigravityProbe("", home),
		},
		Plan: func(ctx context.Context) usage.Plan { return usage.ClaudePlan(ctx, "") },
	}
	if deps.DB != nil {
		service.Store = usage.NewStore(deps.DB)
		service.DB = deps.DB
	}

	return usage.NewService(service)
}

// gitRemotes answers "what does this repository point at", for the provider detection that links a
// project to its pull-request host. The provider package asks in its own terms so a remote scan is
// testable without a repository on disk.
type gitRemotes struct{}

func (gitRemotes) ListRemotes(ctx context.Context, repoPath string) ([]providers.Remote, error) {
	found, err := git.ListRemotes(ctx, repoPath)
	if err != nil {
		return nil, err
	}
	remotes := make([]providers.Remote, 0, len(found))
	for _, remote := range found {
		remotes = append(remotes, providers.Remote{Name: remote.Name, URL: remote.URL})
	}
	return remotes, nil
}

// gitFetcher brings refs in before a review reads them.
//
// The review pipeline asks in its own terms — fetch this repository, fetch these refspecs — and
// every call through it is best-effort at the call site: being offline makes a review weaker, not
// impossible.
type gitFetcher struct{ network git.Network }

func (f gitFetcher) Fetch(ctx context.Context, repo string) error {
	return f.network.Fetch(ctx, repo, nil)
}

func (f gitFetcher) FetchRefspecs(ctx context.Context, repo, remote string, refspecs []string) error {
	return f.network.FetchRefspecs(ctx, repo, remote, refspecs)
}

// providerCredentials answers whether a host or organisation is already connected, and hands over
// its token when it is.
//
// The key formats stay in the credential store, which owns them as `VERBATIM` contracts — this
// adapter is the only place that knows both those formats and the questions the providers ask. It
// also translates the store's two actionable failures into the provider package's own, so the
// decision about the `CREDENTIAL_REFUSED: ` sentinel stays at the command boundary (`XLANG-012`)
// rather than travelling with every read.
type providerCredentials struct {
	store *security.Store
	// settings holds the organisations saved in Settings, spelled as the user typed them; nil where
	// there is no database. It is what lets a lookup ignore case (PROV-050).
	settings settingReader
}

func (c providerCredentials) HasGitHubToken(host string) (bool, error) {
	return c.store.Has(security.GitHubTokenKey(host))
}

func (c providerCredentials) HasADOPAT(org string) (bool, error) {
	present, err := c.store.Has(security.ADOPATKey(org))
	if err != nil || present {
		return present, err
	}
	saved, ok, err := c.savedSpelling(org)
	if err != nil || !ok {
		return false, err
	}
	return c.store.Has(security.ADOPATKey(saved))
}

func (c providerCredentials) GitHubToken(host string) (string, error) {
	return c.read(security.GitHubTokenKey(host))
}

func (c providerCredentials) ADOPAT(org string) (string, error) {
	pat, err := c.read(security.ADOPATKey(org))
	if !errors.Is(err, providers.ErrNoCredential) {
		return pat, err
	}
	saved, ok, lookupErr := c.savedSpelling(org)
	if lookupErr != nil {
		return "", lookupErr
	}
	if !ok {
		return "", err
	}
	return c.read(security.ADOPATKey(saved))
}

// savedSpelling finds the saved organisation that names `org` with different capitals. Azure DevOps
// treats `Achsdev` and `achsdev` as one organisation, but the keychain does not, and an org read off
// a remote URL is lower-case while the one typed in Settings may not be.
func (c providerCredentials) savedSpelling(org string) (string, bool, error) {
	if c.settings == nil {
		return "", false, nil
	}
	// The providers' credential interface carries no context, and this is one local SQLite read.
	orgs, err := savedADOOrgs(context.Background(), c.settings)
	if err != nil {
		return "", false, fmt.Errorf("reading the saved Azure DevOps organisations: %w", err)
	}
	saved, ok := sameOrgOtherCase(org, orgs)
	return saved, ok, nil
}

func (c providerCredentials) read(key string) (string, error) {
	secret, err := c.store.Get(key)
	switch {
	case errors.Is(err, security.ErrNoEntry):
		return "", providers.ErrNoCredential
	case errors.Is(err, security.ErrRefused):
		// Both errors are wrapped: the platform's own words are kept after the marker — "User
		// interaction is not allowed" says something a generic sentence does not — and a caller
		// that knows the credential store can still match its error too.
		return "", fmt.Errorf("%w: %w", providers.ErrCredentialRefused, err)
	case err != nil:
		return "", err
	}
	return secret, nil
}

// dbPasswords is the schema designer's half of the same seam (DBML-024).
//
// Separate from `providerCredentials` because the questions are different — a provider asks "is this
// host connected", a database asks for one secret by connection id — and because this one is keyed
// by id rather than by host: renaming a server must not strand its password, and two logins to the
// same server are two secrets.
type dbPasswords struct{ store *security.Store }

func (c dbPasswords) SetDBPassword(connectionID, password string) error {
	return c.store.Set(security.DBPasswordKey(connectionID), password)
}

func (c dbPasswords) DBPassword(connectionID string) (string, error) {
	secret, err := c.store.Get(security.DBPasswordKey(connectionID))
	if errors.Is(err, security.ErrNoEntry) {
		// No stored password is an ordinary state — a database that takes none, or a connection
		// saved before one was set — and not a failure to read.
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return secret, nil
}

func (c dbPasswords) DeleteDBPassword(connectionID string) error {
	return c.store.Delete(security.DBPasswordKey(connectionID))
}

// BuildRegistry registers every command and seals the registry.
//
// It lives here rather than inline in main for one reason: the command-coverage contract test
// (§9.4 #1) has to inspect the *real* registry, not a copy of the wiring that can drift from it.
// A test that builds its own list would pass on the day someone forgot to add a line to main.
//
// The order matches the 2.x composition root. It has no functional meaning — the registry is a map
// and panics on a duplicate either way — but keeping it makes the two files diffable while the
// port is in progress.
// BuildRegistry wires every feature and answers the registry plus a failure observer.
//
// The observer is the usage indicator's hook: every command's error passes through the bridge's
// recorder, so that is where a quota refusal is noticed, and composition is what connects the two
// without either package learning about the other (USAGE-006). A caller with no use for it — the
// contract test — discards it.
func BuildRegistry(deps Deps) (*bridge.Registry, func(method string, err error)) {
	registry := bridge.NewRegistry()

	platform.Register(registry, platform.Deps{Paths: deps.Paths})

	credentials := deps.Credentials
	if credentials == nil {
		credentials = security.NewStore()
	}
	security.Register(registry, security.Deps{Store: credentials})

	// The workspace store is built before git because git asks it one question — who commits in
	// this directory (WS-008) — and nil when the database did not open, which git handles by
	// falling back to the repository's own config.
	clock := storage.SystemClock{}
	var workspaceStore *workspaces.Store
	if deps.DB != nil {
		workspaceStore = workspaces.NewStore(deps.DB, clock)
	}

	// Git otherwise needs no database: it reads and writes the user's repositories directly, so it
	// keeps working when the storage stage failed — which is also when someone is most likely to be
	// trying to get their work out.
	//
	// The nil check is not redundant with the one inside resolveAuthor: a nil *workspaces.Store in
	// a non-nil interface is a typed nil, and calling through it would panic instead of falling
	// back. The interface is left genuinely nil instead.
	gitDeps := git.Deps{Emitter: deps.Emitter, WorktreeRoot: deps.Paths.Worktrees()}
	if workspaceStore != nil {
		gitDeps.Identity = workspaceStore
	}
	git.Register(registry, gitDeps)

	// Files needs no database either, for the same reason git does not: it reads and writes the
	// user's own tree.
	files.Register(registry, files.Deps{Opener: deps.Opener, Checkpointer: gitCheckpointer{}})
	watchers := deps.Watchers
	if watchers == nil {
		watchers = files.NewWatcherRegistry(deps.Emitter)
	}
	files.RegisterWatcher(registry, watchers)

	terminals := deps.Terminals
	if terminals == nil {
		terminals = terminal.NewRegistry(deps.Emitter)
	}
	// What an agent is handed to ask about its repository: a console's (AGT-018), and an unattended
	// turn's from the same list (TASK-037).
	agentTools := agentContext{executable: currentExecutable(), store: workspaceStore, paths: deps.Paths}
	terminal.Register(registry, terminals, agentTools)
	// What the checkout looked like as each turn of an agent began, to go back to (AGT-027).
	terminals.OnAgentTurn(snapshotTurn)

	// The diagram editor walks a folder and nothing else — no database, no credential, no emitter —
	// so it registers here with the rest of what survives a failed storage stage, and takes no deps
	// at all (DIAG-002).
	diagram.Register(registry)

	// The code map is registered further down, once the AI layer exists: asking about the code goes
	// through it (CODEMAP-014).

	// The usage indicator is registered further down, once the AI router exists: it needs to ask
	// which engine is active in order to attribute a quota failure to the provider that hit it
	// (USAGE-006).

	// The AI routing and the Settings queries need no database: a nil settings reader resolves to
	// the built-in defaults, so an install whose storage failed can still be configured. The run
	// lifecycle and the operations that use it arrive with the rest of Phase 4.
	var aiSettings ai.SettingsReader
	if workspaceStore != nil {
		aiSettings = workspaceStore
	}
	runs := deps.AIRuns
	if runs == nil {
		runs = ai.NewRunRegistry(deps.Emitter, 0)
	}
	var (
		aiProjects ai.ProjectPaths
		aiPrompts  ai.ProjectPrompts
		aiTurns    ai.TurnRecorder
	)
	if workspaceStore != nil {
		aiProjects = projectPaths{store: workspaceStore}
		aiPrompts = projectPaths{store: workspaceStore}
	}
	if deps.DB != nil {
		// Chat history is the one AI dependency that genuinely needs the database. Without it a
		// turn still answers and simply is not remembered, which beats refusing to answer.
		aiTurns = chatTurns{store: activity.NewStore(deps.DB, clock)}
	}

	// One client for the whole process — the AI HTTP engines, both providers, the work items and
	// the updater. Built here rather than per feature: it is where the connection pool, the proxy
	// setting and the one-retry-for-a-bodyless-request rule (PROV-049) live.
	httpClient := platform.NewSharedHTTPClient()
	aiRouter := ai.NewRouter(aiSettings)

	// Checking what an agent did in its worktree (AGT-023): the project's verification command is
	// the one a fix is checked with (AI-062), run the same way.
	agentWork := agentwork.Deps{
		WorktreeRoot:  deps.Paths.Worktrees(),
		VerifyCommand: aiRouter.FixVerifyCommand,
		Run:           ai.RunVerification,
	}
	agentwork.Register(registry, agentWork)
	ai.Register(registry, ai.Deps{
		Router:       aiRouter,
		Catalogue:    aiCatalogue(httpClient, credentials),
		Runs:         runs,
		Operations:   ai.NewOperations(aiRouter, runs, httpClient, credentials),
		Conflicts:    gitConflicts{},
		Projects:     aiProjects,
		Turns:        aiTurns,
		Checkpoints:  aiCheckpoints{},
		Branches:     gitBranches{},
		Prompts:      aiPrompts,
		Diffs:        gitBranches{},
		FixWorktrees: gitFixWorktrees{root: deps.Paths.Worktrees()},
	})

	// The code map reads a folder and runs the user's own go and node — no database, no credential —
	// so it survives a failed storage stage (CODEMAP-012). Its emitter reports build progress; an AI
	// run it starts is handed this very binary as the map's MCP server (CODEMAP-015).
	var opener codemap.FileOpener
	if deps.Opener != nil {
		opener = deps.Opener
	}
	codemap.Register(registry, codemap.Deps{
		Service:    codemap.NewService(codemap.DiscoverTools, deps.Emitter),
		AI:         ai.NewOperations(aiRouter, runs, httpClient, credentials),
		Executable: currentExecutable(),
		// Archify pages are the app's own output, kept beside its logs rather than written into
		// the repository the user is reading (CODEMAP-017).
		OutputDir: filepath.Join(deps.Paths.Base(), "codemap", "archify"),
		Opener:    opener,
	})

	// The code map's drawn view reads any repository with nothing installed (REPOMAP-001), and
	// keeps each one's index beside the Archify pages so the next start reads only what changed.
	maps := repomap.NewService(repomap.CacheDir(deps.Paths.Base()))
	repomap.Register(registry, repomap.Deps{Service: maps})

	// Validating and rendering Archify documents, the pages the in-app viewer serves, and the
	// diagrams a model draws by reading the repository (ARCHIFY-002 … ARCHIFY-010). The pages are
	// derived, so they live in the app's data folder; a model's run is offered this binary as the
	// map's MCP server, as the code map's questions are.
	var pageOpener archify.FileOpener
	if deps.Opener != nil {
		pageOpener = deps.Opener
	}
	var mapTools func(root string) (string, func(), error)
	if executable := currentExecutable(); executable != "" {
		mapTools = func(root string) (string, func(), error) { return codemap.WriteMCPConfig(executable, root) }
	}
	archify.Register(registry, archify.Deps{
		Runtime: func() archify.Runtime {
			tools := codemap.DiscoverTools()
			return archify.Runtime{Node: tools.Node, Path: tools.Path}
		},
		ViewDir:   archify.ViewDir(deps.Paths.Base()),
		Opener:    pageOpener,
		Maps:      maps,
		AI:        ai.NewOperations(aiRouter, runs, httpClient, credentials),
		MCPConfig: mapTools,
	})

	// What the features need installed and the app does not ship (REQ-001), found where the code
	// map and every child process look for programs, afresh on each check.
	requirements.Register(registry, requirements.Deps{Finder: func() requirements.Finder {
		tools := codemap.DiscoverTools()
		return requirements.Finder{
			Path: tools.Path,
			Lookup: func(name string) string {
				switch name {
				case requirements.Go:
					return tools.Go
				case requirements.Node:
					return tools.Node
				}
				if path, ok := ai.FindOnPath(name); ok {
					return path
				}
				return ""
			},
		}
	}})

	// The agents' CLIs, kept current with the installer each came from (CLI-001). No database.
	agentcli.Register(registry, &agentcli.Service{
		Find:    ai.FindOnPath,
		Resolve: filepath.EvalSymlinks,
		All:     ai.FindAllOnPath,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			cmd := proc.Command(ctx, name, args...)
			cmd.Env = proc.Environment(ai.SearchDirs())
			return cmd.CombinedOutput() //nolint:wrapcheck // the caller reads the output, not the error's text
		},
		Registry: "https://registry.npmjs.org",
		HTTP:     httpClient,
		Updated:  ai.ForgetEngineVersions,
	})

	// Everything below needs the database. When the storage stage failed it is nil, and these
	// commands are simply not registered: the window still opens, the renderer's banner says why,
	// and a call to one of them answers `unknown command` rather than dereferencing nil. That is a
	// worse message than "storage is down", so the alternative — registering handlers that all
	// return the start-up error — is the better shape once there is a second phase to justify it.
	if deps.DB != nil {
		// A workspace's database connections keep their passwords in the credential store, which
		// the delete's cascade cannot reach: they are removed first (15-dbml.md DBML-023).
		connections := dbml.Deps{Store: dbml.NewStore(deps.DB, clock), Credentials: dbPasswords{store: credentials}}
		workspaces.Register(registry, workspaces.Deps{
			Store: workspaceStore, Paths: deps.Paths, AgentSeeds: agentSeeds(),
			BeforeDeleteWorkspace: connections.ForgetWorkspace,
		})
		workspaces.RegisterSkills(registry, workspaces.SkillDeps{
			Store:   workspaceStore,
			Paths:   deps.Paths,
			Emitter: deps.Emitter,
		})
		activityStore := activity.NewStore(deps.DB, clock)
		activity.Register(registry, activity.Deps{Store: activityStore})
		// Providers and work items find an organisation's PAT whatever its capitals (PROV-050).
		adoCredentials := providerCredentials{store: credentials, settings: workspaceStore}

		// The review *store* only reads and edits saved runs, so it lands with storage. The
		// pipeline that produces them — running a review, reconciling, posting — is Phase 5 and
		// will add its own Register.
		review.RegisterStore(registry, review.Deps{Store: review.NewStore(deps.DB, clock)})

		// What the user asked agents to do (23-agent-tasks.md). Stored only: a task's live half is
		// its console's, which the terminal registry owns.
		//
		// The other way to run one has no console (TASK-005): the runner hands its turns to the AI
		// layer and tells the renderer what became of them. A turn the last run of the app left
		// marked as going is closed here — none outlives the process — off the start-up path.
		taskStore := agenttasks.NewStore(deps.DB, clock)
		taskRunner := agenttasks.NewRunner(taskStore,
			taskEngine{ai: ai.NewOperations(aiRouter, runs, httpClient, credentials)},
			taskWorkplace{
				projects: workspaceStore, root: deps.Paths.Worktrees(), verifyCommand: aiRouter.FixVerifyCommand,
				servers: agentTools.Servers, skills: agentTools.SkillsPlugin,
			},
			deps.Emitter)
		// A pipeline out of quota waits for it instead of halting (TASK-016): the AI layer knows
		// what an engine out of quota says, and the setting whether waiting is wanted.
		taskRunner.Configure(agenttasks.Policy{QuotaSignal: ai.QuotaSignal, AutoResume: aiRouter.PipelinesAutoResume})
		// Off the start-up path: the turns the last run left mid-way are closed, and then a
		// pipeline it left waiting is taken up again.
		safego.Go("agent-runs-abandoned", taskRunner.TakeUp)
		agenttasks.Register(registry, agenttasks.Deps{Store: taskStore, Runner: taskRunner})

		// A workspace's configuration as a file (09-workspace-scoped.md WS-014): it reads and
		// writes through the two stores above, so it holds nothing of its own.
		workspaceconfig.Register(registry, workspaceConfigDeps(workspaceStore, taskStore, deps.Paths))

		// The providers read and write the project row and file a decision in the project's
		// history, so they need the database.
		providerDeps := providers.Deps{
			Projects:    workspaceStore,
			Remotes:     gitRemotes{},
			Credentials: adoCredentials,
			Activity:    activityStore,
			HTTP:        httpClient,
		}
		providers.Register(registry, providerDeps)

		// The review pipeline. Publishing goes through the same host resolution the provider
		// commands dispatch through, so a review cannot post to a host the sidebar would not have
		// listed from; and the run reads its methodology, contexts and MCP servers from the same
		// workspace store Settings writes them to.
		reviewOperations := ai.NewOperations(aiRouter, runs, httpClient, credentials)
		stories := userstory.Reader{HTTP: httpClient, Credentials: adoCredentials}
		pipeline := review.PipelineDeps{
			Store:    review.NewStore(deps.DB, clock),
			Hosts:    providerDeps,
			Projects: workspaceStore,
			AI:       reviewOperations,
			Assist:   reviewOperations,
			Fetcher:  gitFetcher{network: git.NewNetwork(deps.Emitter)},
			Activity: activityStore,
			Paths:    deps.Paths,
			// The same index the code map draws from: what a change touches and who uses it
			// (REVIEW-051).
			Maps:     maps,
			Verifies: aiRouter.VerifiesReviews,
			Stories:  stories,
		}
		review.RegisterPublishing(registry, pipeline)
		review.RegisterPipeline(registry, pipeline)
		review.RegisterAssistance(registry, pipeline)

		// The AI's review of local changes. It shares the AI operations with the pull-request review,
		// and reads an attached user story with the same HTTP client and the same PATs the
		// providers use: a board and a repository live on the same host (STORY-001).
		changes := changereview.Deps{
			Workspaces: workspaceStore,
			Prompts:    workspaceStore,
			AI:         reviewOperations,
			Activity:   activityStore,
			Stories:    stories,
			Paths:      deps.Paths,
		}
		changereview.Register(registry, changes)

		// The AI's review of an agent's worktree (AGT-025) is the analysis of local changes pointed
		// at another checkout, so it is that orchestration and not a second one.
		agentWork.Review = func(ctx context.Context, work agentwork.Work) (string, error) {
			text, err := changes.ReviewWorktree(ctx, work.ProjectID, work.RunID, work.Branch, work.Target, work.Worktree, work.StoryURL)
			return text, changereview.ReviewError(err)
		}
		agentwork.RegisterReview(registry, agentWork)

		// The API workbench's own data: collections, environments, history and the cookie jar.
		apiclient.RegisterStore(registry, apiclient.Deps{
			Store: apiclient.NewStore(deps.DB, clock),
		})

		// The schema designer keeps two things: where a person dragged each table, and which
		// databases they saved. The password for one of those never appears in either — it goes to
		// the credential store, and the type that crosses the bridge has no field for it.
		dbmlDeps := dbml.Deps{
			Store:       dbml.NewStore(deps.DB, clock),
			Credentials: dbPasswords{store: credentials},
			AI:          ai.NewOperations(aiRouter, runs, httpClient, credentials),
			// InterSystems IRIS goes through its own ODBC kit, fetched into {base}/drivers the
			// first time an IRIS connection is opened (15-dbml.md DBML-030).
			ODBC: irisodbc.New(deps.Paths, httpClient),
		}
		dbml.Register(registry, dbmlDeps)

		// The table browser reads and edits the rows of the same saved connections
		// (26-db-browser.md), through the same store and the same credentials.
		dbbrowse.Register(registry, dbbrowse.Deps{Connections: dbmlDeps})
	}

	// The workbench's transports, registered outside the database block on purpose: they need no
	// storage, so an install whose database did not open can still send one request by hand —
	// which is when somebody is most likely to want to.
	apiclient.RegisterHTTP(registry, apiclient.HTTPDeps{Cancels: apiclient.NewCancels()})
	apiclient.RegisterStreams(registry, apiclient.StreamDeps{
		Streams: apiclient.NewStreams(deps.Emitter),
	})

	// The updater, outside the database block for the same reason the transports are: an install
	// whose storage failed is the one most likely to be fixed by the next version, and an updater
	// that needed the database would be unreachable exactly when it is wanted. It takes the same
	// credential adapter the providers do — the feed is read with the user's own GitHub token.
	update.Register(registry, update.Deps{
		Version:     deps.Version,
		Credentials: providerCredentials{store: credentials},
		HTTP:        httpClient,
		Emitter:     deps.Emitter,
		Opener:      deps.Opener,
	})

	// Last, because it asks the router which engine is active (USAGE-006). Everything else about it
	// survives a failed storage stage: without a database it loses the learned ceilings and the
	// activity counts and still reports consumption, reset times and resources.
	usageService := newUsageService(deps, aiRouter.ActiveProvider)
	usage.Register(registry, usageService)

	registry.Seal()
	return registry, usageService.NoteFailure
}
