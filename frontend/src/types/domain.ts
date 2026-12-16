export interface Workspace {
  id: string;
  name: string;
  icon: string;
  color: string;
  sort_order: number;
  created_at: string;
  /** Commit-identity override (WS-008): both null means "use the global git identity". */
  git_name: string | null;
  git_email: string | null;
}

export interface Project {
  id: string;
  workspace_id: string;
  name: string;
  local_path: string;
  remote_url: string | null;
  color: string;
  icon: string;
  ado_org: string | null;
  ado_project: string | null;
  ado_repo_id: string | null;
  github_owner: string | null;
  github_repo: string | null;
  github_host: string | null;
  sort_order: number;
  created_at: string;
  /** The project's own answer to "fetch when I am opened?"; null follows the setting (GIT-056). */
  fetch_on_open: ProjectFetchOnOpen | null;
}

export type ProjectFetchOnOpen = "always" | "never";

export interface NewProject {
  workspace_id: string;
  name: string;
  local_path: string;
  remote_url: string | null;
  /** Omit to let `workspaceStore.addProject` pick the least-used hue — see `lib/ui/projectColor.ts`. */
  color?: string;
  icon: string;
  ado_org: string | null;
  ado_project: string | null;
  ado_repo_id: string | null;
  github_owner: string | null;
  github_repo: string | null;
  github_host: string | null;
}

/** A saved GitHub connection — one per host (github.com or an Enterprise Server). Persisted as
 * the `github_connections` app-setting (JSON); the token itself lives in the OS keychain. */
export interface GithubConnection {
  host: string;
  username: string;
}

/** A saved Azure DevOps connection — one per organization. Persisted as the `ado_connections`
 * app-setting (JSON); the PAT itself lives in the OS keychain, keyed per org. */
export interface AdoConnection {
  org: string;
}

export interface FileStatusEntry {
  path: string;
  status: string;
}

export interface RepoStatusInfo {
  staged: FileStatusEntry[];
  unstaged: FileStatusEntry[];
  untracked: FileStatusEntry[];
  conflicted: FileStatusEntry[];
  current_branch: string | null;
  is_detached: boolean;
}

export interface CommitInfo {
  id: string;
  short_id: string;
  summary: string;
  author_name: string;
  author_email: string;
  timestamp: number;
  parent_ids: string[];
  refs: string[];
}

export interface BranchInfo {
  name: string;
  is_head: boolean;
  is_remote: boolean;
  upstream: string | null;
  ahead: number;
  behind: number;
  target: string | null;
}

export interface StashInfo {
  index: number;
  message: string;
  oid: string;
}

export interface RemoteInfo {
  name: string;
  url: string;
}

export interface GitIdentity {
  name: string | null;
  email: string | null;
}

export interface FileEntry {
  name: string;
  path: string;
  is_dir: boolean;
}

export interface MergeOutcome {
  status: "up_to_date" | "fast_forward" | "merged" | "conflicts";
  conflicts: string[];
}

/** What keeping a console's worktree up with the branch it was made from found or did (AGT-041). */
export interface WorktreeSync {
  status: "current" | "advanced" | "behind" | "blocked" | "diverged" | "busy" | "untracked";
  /** The branch the worktree was made from; "" when untracked. */
  base: string;
  /** What it was compared with: the base, or its upstream when that is further along. */
  target: string;
  /** The target's commits the worktree lacks; the agent branch's own. */
  behind: number;
  ahead: number;
  /** What a fast-forward brought, or what the target holds that the worktree lacks. */
  files: string[];
  /** `<short sha> <subject>`, at most 20. */
  commits: string[];
  /** Git's own words when a fast-forward was refused. */
  message: string | null;
}

/** What bringing a worktree's work into its target's checkout left (GIT-057). */
export interface LandOutcome {
  status: "landed" | "conflicts" | "nothing";
  target: string;
  /** The working tree that received the changes. */
  checkout: string;
  /** Paths written or removed there, conflicted ones included. */
  files: string[];
  conflicts: string[];
  /** Whether the worktree and its agent branch are gone, and why not. */
  removed: boolean;
  remove_error: string | null;
}

/** Whether a checkout's unresolved conflicts were left by a landing, and from which branch (GIT-057). */
export interface Landing {
  pending: boolean;
  branch: string;
}

export interface ConflictFile {
  path: string;
}

export interface DiffLine {
  origin: string;
  content: string;
  old_lineno: number | null;
  new_lineno: number | null;
}

export interface DiffHunkInfo {
  header: string;
  lines: DiffLine[];
}

export interface FileDiffInfo {
  old_path: string | null;
  new_path: string | null;
  status: string;
  hunks: DiffHunkInfo[];
}

/**
 * How applying a stash went (GIT-015).
 *
 * Only `"applied"` removed the entry — libgit2 leaves the stash in place for every other outcome,
 * which is what makes a conflicting pop recoverable rather than a loss.
 */
export type StashApplyOutcome = "applied" | "conflicts" | "not_found" | "uncommitted_changes" | "unknown";

/** One file a commit touched, without its diff — what the graph expands a commit into (GIT-035). */
export interface CommitFileInfo {
  old_path: string | null;
  new_path: string | null;
  status: string;
}

/** A credential-looking match found in the staged diff by the pre-commit secret scanner. */
export interface SecretHit {
  file: string;
  line: number;
  rule: string;
  rule_name: string;
  severity: "critical" | "warning";
  preview: string;
}

export interface ReviewContext {
  id: string;
  workspace_id: string;
  name: string;
  content: string;
  enabled: boolean;
  created_at: string;
  /** The context folder this context is read from (REVIEW-056); "" for one that is its own text. */
  folder_id: string;
  /** Which of the folder's files: `[dir/]name` patterns by comma or line; "" is its Markdown. */
  patterns: string;
  /** The one project whose reviews it briefs (REVIEW-057); "" for every review of the workspace. */
  project_id: string;
}

/** One file a folder-fed review context matched, and what became of it (REVIEW-056). */
export interface FolderContextFile {
  path: string;
  chars: number;
  skipped: "" | "secret" | "binary" | "unreadable" | "budget";
  cut: boolean;
}

/** What a review context would read from its folder: the account, never the text. */
export interface FolderContextPreview {
  files: FolderContextFile[];
  chars: number;
  limit: number;
}

/** A saved PR-review run as listed in the memory manager (slim projection, no heavy text). */
export interface ReviewRunSummary {
  id: string;
  project_id: string;
  project_name: string;
  pr_id: number;
  pr_title: string;
  iter: number;
  level: string;
  findings_count: number;
  created_at: string;
}

/** One finding inside a saved run's `findings` JSON (mirrors the sidecar's `MemoryFinding`). */
export interface SavedFinding {
  id: string;
  severity: string;
  tipo: string;
  categoria: string;
  subtitulo: string;
  archivo: string | null;
  lineas: string | null;
  confianza: number | null;
  estado: string;
  thread_id?: number | null;
  introducido_en_iter: number;
  resuelto_en_iter?: number | null;
  motivo_descarte?: string | null;
  delta?: string | null;
}

/** Full content of one saved review run, for the in-app viewer / export. */
export interface ReviewRunDetail {
  id: string;
  project_id: string;
  pr_id: number;
  iter: number;
  level: string;
  /** Run metadata as a JSON string (ReviewMeta). */
  meta: string;
  review_md: string;
  diff: string;
  /** Parsed findings as a JSON string. */
  findings: string;
  created_at: string;
}

/** A user-defined SDD/Harness agent (role): name, role, model, prompt, on/off. */
export interface WorkspaceAgent {
  id: string;
  workspace_id: string;
  name: string;
  role: string;
  provider: string;
  model: string;
  /** The reasoning effort its turns ask for; "" for the engine's own default (TASK-034). */
  effort: string;
  prompt: string;
  enabled: boolean;
  sort_order: number;
  created_at: string;
}

export interface WorkspaceSkill {
  id: string;
  workspace_id: string;
  skill_name: string;
  source_repo: string;
  enabled: boolean;
  installed_at: string;
}

export interface WorkspaceMcp {
  id: string;
  workspace_id: string;
  name: string;
  command: string;
  args: string;
  env: string;
  enabled: boolean;
  created_at: string;
}

/** A folder outside the repository that a workspace's agents are handed (WS-012). */
export interface ContextFolder {
  id: string;
  workspace_id: string;
  path: string;
  /** What it is for and when to turn to it: what lets an agent decide by itself. */
  purpose: string;
  /** The agent may change what is in it. Off unless the person turns it on. */
  writable: boolean;
  /** With `writable`: only a pipeline's context step may change it; every other agent reads it (WS-013). */
  closing_only: boolean;
  enabled: boolean;
  created_at: string;
}

export interface ActivityLogEntry {
  id: string;
  project_id: string;
  /** The conversation this turn belongs to (app-minted, stable), not the engine's session token. */
  session_id: string | null;
  /** The engine's resume token for this turn, when it reported one — used to carry a reopened
   * conversation forward on the CLI's side. */
  engine_session_id: string | null;
  question: string;
  answer: string;
  /** JSON array of `{stream, line}` with what the engine printed while working on this turn, so a
   * finished answer can still show how it got there. `null` for turns recorded before traces. */
  trace: string | null;
  created_at: string;
  /** How long the engine took to answer, in ms. `null` for turns recorded before this was tracked. */
  response_time_ms: number | null;
  /** True when the turn failed — `answer` then holds the engine's error text. */
  is_error: boolean;
  /** Provider id that answered this turn (`claude`, `codex`, …), recorded at the time it ran so a
   * reopened conversation isn't relabelled by today's routing. `null` for older turns. */
  provider: string | null;
  /** Model the CLI reported for this turn. `null` for older turns, or when it didn't report one. */
  model: string | null;
  /** Version of the engine CLI that answered this turn. `null` for older turns. */
  engine_version: string | null;
}

export interface JobHistoryEntry {
  id: string;
  project_id: string;
  kind: string;
  label: string;
  custom_label: string | null;
  status: string;
  result: string | null;
  error: string | null;
  meta: string;
  created_at: string;
}

export interface ChatConversationSummary {
  session_id: string;
  project_id: string;
  title: string;
  created_at: string;
  updated_at: string;
  turn_count: number;
}

export interface PrThreadComment {
  author: string;
  content: string;
  published_date: string;
}

export interface PrCommentThread {
  id: number;
  file_path: string | null;
  start_line: number | null;
  end_line: number | null;
  comments: PrThreadComment[];
}

/** One check on a pull request's head, in the five states both hosts collapse into (REVIEW-054). */
export interface PrCheck {
  name: string;
  state: "passed" | "failed" | "running" | "skipped" | "cancelled";
  /** "" when the host gave none. */
  url: string;
  /** What the host itself says about how it ended; "" when it says nothing. */
  detail: string;
}

/** Why a pull request's CI failed (REVIEW-054). The three parts are "" when the model did not keep
 * to its headings — `raw` is then the answer to show. */
export interface CiFailureAnalysis {
  failed: string;
  cause: string;
  fix: string;
  raw: string;
}

export interface GitProgressEvent {
  op: string;
  line: string;
}

export interface GitDoneEvent {
  op: string;
  success: boolean;
  message: string;
}

export type ThemePreference = "light" | "dark" | "system";

export interface AdoProject {
  id: string;
  name: string;
}

export interface AdoRepo {
  id: string;
  name: string;
}

export type VcsProvider = "azure" | "github";

/** AI-drafted PR title + body, returned by `generate_pr_description` to prefill the create form. */
export interface PrDescriptionDraft {
  title: string;
  body: string;
}

export interface PullRequestSummary {
  id: number;
  title: string;
  description: string;
  status: "open" | "draft" | "merged" | "closed";
  source_branch: string;
  target_branch: string;
  author: string;
  created_at: string;
  url: string;
  /** Which host this PR came from — drives the "view on…" link and post-confirmation copy. */
  provider: VcsProvider;
}

export type AutoLinkResult =
  | { status: "Linked"; project: Project }
  | { status: "NeedsToken"; provider: VcsProvider; identifier: string }
  | { status: "NotDetected" };

/** The decision the signed-in user has already recorded on a pull request, as its host reports it
 * — so a vote cast on the website counts the same as one cast here. Drives whether the approve /
 * request-changes buttons are still offered. */
export type PrDecision = "approved" | "changes_requested" | "none";

/** What a PR decision left behind: the pull request as the host now reports it, and the Activity
 * row the action was filed under. */
export interface PrActionOutcome {
  pr: PullRequestSummary;
  activity: JobHistoryEntry;
}

/** What a pasted pull-request link turned out to be. `Ready` is the happy path: the PR was read
 * from its host *and* matched to a local repository (linked on the spot if it wasn't already), so
 * everything downstream — diff, findings, comments, review memory — works exactly as it does for
 * a PR picked from the sidebar. */
export type PrLinkResolution =
  | {
      status: "Ready";
      project_id: string;
      workspace_id: string;
      project_name: string;
      pr: PullRequestSummary;
    }
  | { status: "NeedsToken"; provider: VcsProvider; identifier: string }
  /** A credential is saved and the host refused it — a different sentence from "connect this
   * organisation", because the user has already done that. Azure DevOps only for now. */
  | { status: "Expired"; provider: VcsProvider; identifier: string }
  | {
      status: "NoLocalRepo";
      provider: VcsProvider;
      repo_label: string;
      /** Clone URL for the "clone it and review" offer. */
      clone_url: string;
      pr: PullRequestSummary;
    }
  | { status: "Unrecognized" };

/**
 * Where a person dragged one table of a schema document (DBML-005).
 *
 * snake_case in both directions: `dbml_load_layout` returns these and `dbml_save_positions` takes
 * them back unchanged. `table_key` is `schema.table` in lower case (`lib/dbml/identifiers.ts`
 * `tableKey`).
 */
export interface DbmlTablePosition {
  table_key: string;
  x: number;
  y: number;
}

/**
 * What the AI is asked to do with a schema document (DBML-016).
 *
 * Here rather than in `lib/dbml/` because it is a wire value — the sidecar's `DbmlAssistant` matches
 * these three strings and answers `unknown DBML assist mode '…'` for anything else — and because
 * `lib/ipc/commands.ts` must not import from `lib/dbml/`, whose entry point drags in the 15 MB
 * parser (DBML-006).
 */
export type DbmlAssistMode = "edit" | "review" | "explain";

/** The engines the schema designer can read a schema out of (DBML-023). */
export type DbmlDriver = "postgres" | "sqlserver" | "mysql" | "sqlite" | "iris";

export const DBML_DRIVERS: readonly DbmlDriver[] = ["postgres", "sqlserver", "mysql", "sqlite", "iris"];

/**
 * A saved database connection.
 *
 * **There is no password field, and that is structural** (DBML-024): it lives in the OS credential
 * store and the sidecar never returns it. `file_path` is SQLite's alternative to host/port/database.
 */
export interface DbmlConnection {
  id: string;
  /** The workspace it belongs to (DBML-023). */
  workspace_id: string;
  name: string;
  driver: DbmlDriver;
  host: string | null;
  port: number | null;
  database: string | null;
  username: string | null;
  file_path: string | null;
  use_tls: boolean;
  /** The table browser refuses every write to it (26-db-browser.md DBB-002). */
  read_only: boolean;
  /** The schemas the explorer and the importer read; empty reads every one (DBB-015). */
  schemas: string[];
  created_at: string;
  updated_at: string;
}

/**
 * What the renderer sends to create or update one.
 *
 * `password` travels in one direction only. Sending it blank leaves whatever is stored alone, which
 * is what lets somebody fix a port without retyping the secret.
 */
export interface NewDbmlConnection {
  id: string | null;
  /** Required. Another workspace's id on an update moves the connection there. */
  workspace_id: string;
  name: string;
  driver: DbmlDriver;
  host: string | null;
  port: number | null;
  database: string | null;
  username: string | null;
  file_path: string | null;
  use_tls: boolean;
  read_only: boolean;
  /** `null` keeps what is stored; `[]` reads every schema (DBB-015). */
  schemas?: string[] | null;
  password: string | null;
}

/** One schema a connection can read, and how many tables it holds (DBB-015). */
export interface DbSchemaInfo {
  name: string;
  tables: number;
}

/** What a real database looks like, read out of it (DBML-025). Structured, not DBML text. */
export interface DbmlSchemaSnapshot {
  tables: DbmlSnapshotTable[];
  refs: DbmlSnapshotRef[];
  enums: DbmlSnapshotEnum[];
}

export interface DbmlSnapshotTable {
  schema: string;
  name: string;
  columns: DbmlSnapshotColumn[];
  indexes: DbmlSnapshotIndex[];
  /** Where an IRIS foreign table reads its rows from; null for every other table. */
  foreign: DbmlForeignSource | null;
}

/** The table of another server an IRIS foreign table projects. IRIS reads it but cannot write it. */
export interface DbmlForeignSource {
  /** The foreign server as IRIS names it — `SQLUSER.MSSQL_SINIESTROSERVER`. */
  server: string;
  /** The remote table as its definition spells it — `siniestro.Siniestro`. */
  table: string;
}

export interface DbmlSnapshotColumn {
  name: string;
  /** As the engine spells it, arguments included — `varchar(120)`. */
  type: string;
  pk: boolean;
  not_null: boolean;
  unique: boolean;
  increment: boolean;
  default_value: string | null;
}

export interface DbmlSnapshotIndex {
  name: string | null;
  columns: string[];
  unique: boolean;
  pk: boolean;
}

export interface DbmlSnapshotRef {
  from_schema: string;
  from_table: string;
  from_columns: string[];
  to_schema: string;
  to_table: string;
  to_columns: string[];
  on_delete: string | null;
  on_update: string | null;
}

export interface DbmlSnapshotEnum {
  schema: string;
  name: string;
  values: string[];
}

// ---------- the table browser (26-db-browser.md) ----------

export interface DbTableRef {
  schema: string;
  name: string;
}

/** `column = value`; a null value is `IS NULL`. What following a foreign key builds (DBB-010). */
export interface DbFilter {
  column: string;
  value: string | null;
}

export interface DbOrder {
  column: string;
  desc: boolean;
}

export interface DbBrowseRequest {
  table: DbTableRef;
  /** A free WHERE condition, as DataGrip's filter bar takes one. One expression: no top-level `;`. */
  where: string;
  filters: DbFilter[];
  order_by: DbOrder[];
  limit: number;
  offset: number;
}

export interface DbColumn {
  name: string;
  type: string;
  editable: boolean;
}

/** One page of a table. Every value is text or null (DBB-005). */
export interface DbPage {
  columns: DbColumn[];
  rows: (string | null)[][];
  has_more: boolean;
  /** What picks out one row; empty means the table cannot be edited (DBB-007). */
  key_columns: string[];
  read_only: boolean;
  /** Why no row can be edited; null when rows can be (DBB-007). */
  read_only_reason: DbEditBlock | null;
}

/** Why no row of a table can be edited, as a page and a console result both say it. */
export type DbEditBlock = "read_only" | "no_key" | "foreign_table";

export type DbRowValues = Record<string, string | null>;

export interface DbChanges {
  updates: { key: DbRowValues; set: DbRowValues }[];
  inserts: DbRowValues[];
  deletes: { key: DbRowValues }[];
}

export interface DbApplyResult {
  /** The statements, values written in for reading; what runs is parameterised. */
  statements: string[];
  updated: number;
  inserted: number;
  deleted: number;
}

export interface DbStatement {
  text: string;
  writes: boolean;
}

export interface DbConsoleResult {
  needs_confirmation: boolean;
  /** `"read_only"` when a write was refused; nothing ran. */
  refused: string | null;
  statements: DbStatement[];
  columns: DbColumn[];
  rows: (string | null)[][];
  truncated: boolean;
  affected: number;
  executed: number;
  elapsed_ms: number;
  /** The table the result was read from, when the script is one SELECT of one table (DBB-006). */
  source: DbTableRef | null;
  /** What picks out a row of `source`; empty when the result cannot be edited. */
  key_columns: string[];
  /** Why a result with rows cannot be edited; null when it can, or when there is no result. */
  read_only_reason: DbEditBlock | "query" | "key_missing" | null;
}

/**
 * How much can be known about one AI provider's consumption (USAGE-004).
 *
 * `measured` — the provider writes a transcript this app can read.
 * `unlimited` — a local engine, metered by nothing at all.
 * `unavailable` — it publishes no readable consumption, so nothing is shown rather than guessed.
 */
export type UsageState = "measured" | "unlimited" | "unavailable";

/** One model's share of a metered window. */
export interface UsageModel {
  model: string;
  tokens: number;
}

/**
 * Where a percentage came from (USAGE-011).
 *
 * `reported` — the provider's own figure, read from its CLI. `observed` — divided by a ceiling this
 * app watched the user reach. They are not the same claim, and the panel does not present them as
 * though they were. Empty when there is no percentage at all.
 */
export type UsagePercentSource = "reported" | "observed" | "";

/**
 * One metered stretch of time (USAGE-003).
 *
 * `percent` is null when neither source has anything to say. `ceiling` is set only for an
 * `observed` percentage: a reported share arrives with no denominator attached. Null and zero are
 * different answers and the panel draws them differently.
 */
export interface UsageWindow {
  tokens: number;
  percent: number | null;
  source: UsagePercentSource;
  ceiling: number | null;
  started_at: string;
  resets_at: string;
  burn_per_hour: number;
  models: UsageModel[];
}

/** One agent's consumption, in both windows a subscription is metered against. */
export interface UsageProvider {
  provider: string;
  state: UsageState;
  plan: string;
  session: UsageWindow | null;
  week: UsageWindow | null;
}

/**
 * What the CoraFlow process costs the machine (USAGE-007).
 *
 * The Go process only — the renderer runs in a WebView process of its own that nothing here can
 * see, which is why the panel labels this as the process rather than as "the app". `sampled` is
 * false on the first reading, which has no previous one to rate against.
 */
export interface UsageResources {
  cpu_percent: number;
  memory_bytes: number;
  sampled: boolean;
}

/** The room the app's own files take. `complete` is false when the sweep hit its limit. */
export interface UsageData {
  bytes: number;
  complete: boolean;
}

/** What the app has been used for in the trailing week, counted from tables already being written. */
export interface UsageActivity {
  conversations: number;
  jobs: number;
}

/** Everything the indicator draws, measured at one instant (USAGE-001). */
export interface UsageSnapshot {
  providers: UsageProvider[];
  resources: UsageResources;
  data: UsageData;
  activity: UsageActivity;
  taken_at: string;
}

// ---------- code map (18-code-map.md) ----------

/** What a node of the code map is (CODEMAP-001). */
export type CodemapKind =
  | "func"
  | "method"
  | "type"
  | "interface"
  | "interface_method"
  | "component"
  | "hook"
  | "test"
  | "test_file"
  | "module"
  | "table"
  | "endpoint";

/** How two nodes relate: `cross` is a hop from TypeScript into Go (CODEMAP-004). */
export type CodemapEdgeKind = "call" | "ref" | "render" | "dispatch" | "cross" | "read" | "write" | "mention";

export type CodemapLang = "go" | "ts" | "sql";

/** One language's share of a map. `missing_tool` names a toolchain the machine does not have. */
export interface CodemapLanguageStatus {
  lang: CodemapLang;
  state: "mapped" | "partial" | "missing_tool" | "absent" | "failed";
  files: number;
  symbols: number;
  detail: string;
}

/** What a build of the map produced and what it could not do (CODEMAP-002). */
export interface CodemapStatus {
  root_path: string;
  nodes: number;
  edges: number;
  languages: CodemapLanguageStatus[];
  notes: string[];
  built_at: string;
  duration_ms: number;
  /** The Archify install a flow can be drawn with, "" when there is none (CODEMAP-017). */
  archify: string;
}

/** The stage a build is in, as `codemap:progress` reports it. */
export type CodemapStage = "scanning" | "go" | "typescript" | "linking" | "ready";

export interface CodemapProgressEvent {
  root_path: string;
  stage: CodemapStage;
}

export interface CodemapSymbolRef {
  id: string;
  name: string;
  kind: CodemapKind;
  lang: CodemapLang;
  file: string;
  line: number;
  end_line: number;
  signature: string;
}

export interface CodemapLocation {
  file: string;
  line: number;
}

/** A neighbour; `via` is the interface method or endpoint a caller reaches the symbol through. */
export interface CodemapRelation {
  symbol: CodemapSymbolRef;
  kind: CodemapEdgeKind;
  file: string;
  line: number;
  via: CodemapSymbolRef | null;
}

export interface CodemapTableUse {
  table: CodemapSymbolRef;
  read: boolean;
  write: boolean;
  mention: boolean;
  direct: boolean;
  via: CodemapSymbolRef | null;
}

/** A symbol and its neighbourhood (CODEMAP-008). */
export interface CodemapSymbolDetail {
  symbol: CodemapSymbolRef;
  doc: string;
  parent: CodemapSymbolRef | null;
  bound: string;
  callers: CodemapRelation[];
  callees: CodemapRelation[];
  implementations: CodemapRelation[];
  implements: CodemapRelation[];
  tables: CodemapTableUse[];
  tests: CodemapSymbolRef[];
  unresolved: CodemapLocation[];
}

/** A name resolved: the detail when it names one symbol, the candidates when it names several. */
export interface CodemapSymbolLookup {
  detail: CodemapSymbolDetail | null;
  candidates: CodemapSymbolRef[];
}

export interface CodemapFlowNode {
  symbol: CodemapSymbolRef;
  via: CodemapEdgeKind | "";
  file: string;
  line: number;
  children: CodemapFlowNode[];
  repeat: boolean;
  truncated: boolean;
}

/** Everything a symbol leads to (CODEMAP-009). */
export interface CodemapFlow {
  root: CodemapFlowNode;
  steps: number;
  truncated: boolean;
}

export interface CodemapGoTestGroup {
  package_dir: string;
  tests: string[];
  working_dir: string;
  command: string;
}

export interface CodemapTsTestGroup {
  package_dir: string;
  files: string[];
  runner: string;
  command: string;
}

/** What may break when a symbol changes, and the tests to run (CODEMAP-010). */
export interface CodemapImpact {
  root: CodemapSymbolRef;
  levels: CodemapSymbolRef[][];
  entry_points: CodemapSymbolRef[];
  go_tests: CodemapGoTestGroup[];
  ts_tests: CodemapTsTestGroup[];
  truncated: boolean;
}

export interface CodemapArea {
  path: string;
  lang: CodemapLang;
  symbols: number;
}

export interface CodemapBoundService {
  name: string;
  file: string;
  methods: number;
  called_by: number;
}

export interface CodemapTableSummary {
  table: CodemapSymbolRef;
  readers: number;
  writers: number;
}

export interface CodemapHotspot {
  symbol: CodemapSymbolRef;
  callers: number;
}

/** An AI answer about the code, and the conversation to continue it in (CODEMAP-014). */
export interface CodemapAskAnswer {
  answer: string;
  session_id: string;
}

/** A page Archify rendered and the app opened, and Archify's own report on it (CODEMAP-017). */
export interface CodemapArchifyResult {
  html_path: string;
  diagram_type: "architecture" | "sequence";
  report: string;
}

/** The whole map at a glance (CODEMAP-011). */
export interface CodemapOverview {
  status: CodemapStatus;
  areas: CodemapArea[];
  services: CodemapBoundService[];
  endpoints: number;
  tables: CodemapTableSummary[];
  hotspots: CodemapHotspot[];
}

// ---------- the drawn map (19-repo-map.md, backend/repomap/wire.go) ----------

/** What a declaration is, VERBATIM from `backend/repomap/facts.go`. */
export type RepoMapKind =
  | "class"
  | "interface"
  | "enum"
  | "struct"
  | "record"
  | "mixin"
  | "type"
  | "function"
  | "method"
  | "const"
  | "var";

/** One card: a folder holding everything below it, or a file. */
export interface RepoMapNode {
  /** The folder's or file's path in the repository. */
  id: string;
  label: string;
  folder: boolean;
  files: number;
  declarations: number;
  lines: number;
  /** The language most of its files are written in. */
  language: string;
  /** Files outside the node that import something in it. */
  imported_by: number;
  /** The top-level folder it belongs to; "" for a file at the root. */
  group: string;
}

/** The imports from one node into another; `weight` counts file-to-file imports. */
export interface RepoMapEdge {
  from: string;
  to: string;
  weight: number;
}

export interface RepoMapGraph {
  /** The folder shown; "" is the repository, and what the project view answers. */
  focus: string;
  nodes: RepoMapNode[];
  edges: RepoMapEdge[];
  /** These three describe the whole repository, whatever the focus. */
  files: number;
  declarations: number;
  languages: { language: string; files: number }[];
}

/** How the map was read this time. */
export interface RepoMapBuild {
  files: number;
  /** Files read now rather than taken from the cache. */
  parsed: number;
  millis: number;
  /** False in a build without tree-sitter, where no file has declarations. */
  grammars: boolean;
  /** Code files left out past the map's bound. */
  truncated: number;
  /** Git chose the files, honouring .gitignore and .gitattributes. */
  git: boolean;
}

export interface RepoMapView {
  graph: RepoMapGraph;
  build: RepoMapBuild;
}

export interface RepoMapOutlineRow {
  name: string;
  kind: RepoMapKind;
  line: number;
  end_line: number;
  signature: string;
  depth: number;
}

export interface RepoMapFileDetail {
  path: string;
  language: string;
  lines: number;
  /** False for a language without a grammar: its outline and imports are unknown. */
  parsed: boolean;
  declarations: RepoMapOutlineRow[];
  imports: string[];
  imported_by: string[];
  external: string[];
}

export interface RepoMapDeclHit {
  path: string;
  name: string;
  kind: RepoMapKind;
  line: number;
  end_line: number;
  signature: string;
  /** The declaration it sits inside; "" at the top of its file. */
  parent: string;
  /** Other files that mention it and import its file, or share its package. */
  used_by: number;
}

export interface RepoMapUsage {
  path: string;
  line: number;
  /** The signature of the declaration the mention sits inside; "" at the top level. */
  within: string;
  /** The file imports the declaring one or shares its package; false is a mention by name only. */
  confirmed: boolean;
}

// ---------- Archify documents (20-archify-diagrams.md, backend/archify) ----------

/** What the user's Archify install can do. */
export interface ArchifyStatus {
  installed: boolean;
  version: string;
  /** The install draws class diagrams (its 3.1 line onwards). */
  has_class: boolean;
  /** The command that installs it, for the view to offer when it is missing. */
  install: string;
}

/** A class diagram drawn from the map, ready to be written into the repository. */
export interface ArchifyClassDiagram {
  /** The Archify document, as JSON text. */
  document: string;
  title: string;
  types: number;
  /** Types past the diagram's bound, the least used, left out. */
  omitted: number;
}

/** A program a feature needs and the app does not ship, as found on this machine (REQ-002). */
/** An agent CLI as `agent_cli_status` reports it (CLI-004). */
export interface AgentCliStatus {
  id: string;
  name: string;
  installed: boolean;
  path: string;
  /** Where it was installed from: `npm`, `brew-cask`, `brew-formula` or `native`. */
  method: string;
  version: string;
  latest: string | null;
  outdated: boolean;
  /** A native install that updates itself; CoraFlow still notices when it did. */
  self_updating: boolean;
  can_update: boolean;
  /**
   * Other installs of the same CLI on the search path (CLI-007): a console's shell may run one of
   * these and not `path`, the one read and updated here.
   */
  other_installs: string[];
}

/** What `agent_cli_update` did (CLI-004). */
export interface AgentCliUpdateResult {
  id: string;
  before: string;
  after: string;
  ok: boolean;
  message: string | null;
}

export interface RequirementTool {
  id: "git" | "node" | "go" | "archify";
  installed: boolean;
  /** What it reported, "" when it is not installed or did not say. */
  version: string;
  path: string;
  /** False for an install too old for what it is needed for. */
  supported: boolean;
}

/** The diagrams a model draws by reading the repository (ARCHIFY-007). */
export type ArchifyAiKind = "architecture" | "workflow" | "sequence" | "dataflow" | "lifecycle";

/** A document a model drew — or changed — and the user's Archify accepted (ARCHIFY-007, ARCHIFY-008). */
export interface ArchifyDrawn {
  /** The Archify document, as JSON text. */
  document: string;
  title: string;
  diagram_type: string;
  /** How many times the answer went back to the model to be fixed. */
  rounds: number;
}

/** A topic worth drawing, picked from the map (ARCHIFY-009). */
export interface ArchifySuggestion {
  label: string;
  /** Where it comes from: `path:line`, or the file that names it. */
  hint: string;
  /** What is sent as the topic when it is picked. */
  topic: string;
}

/** A document drawn for the in-app viewer. */
export interface ArchifyRendered {
  /** Where the asset server serves the page, for an iframe. */
  view_url: string;
  /** The page on disk, in the app's data folder — what "open in the browser" opens. */
  html_path: string;
  /** Archify's own receipt; "" when the page was already drawn. */
  report: string;
}

/**
 * Whether the code a document cites changed since the commit it pins (ARCHIFY-011). `unknown` is a
 * document that cannot be asked about: it cites nothing, pins no commit, or pins one this clone
 * does not have.
 */
export interface ArchifyStaleness {
  path: string;
  state: "current" | "stale" | "unknown";
  /** The pinned commit, "" when the document pins none. */
  revision: string;
  /** How many different files the document cites. */
  cited: number;
  /** The cited files that differ from the commit. */
  changed: string[];
}

export interface RepoMapUsageReport {
  declarations: RepoMapDeclHit[];
  usages: RepoMapUsage[];
  /** Files that mention the name but, by their known imports, mean another declaration of it. */
  excluded: number;
}

/** What a terminal session is doing, as Go derives it from its output (AGT-004). */
export type TerminalState = "running" | "waiting_input" | "idle" | "attention" | "exited";

/** What `plan_agent_command` answers: a launch with the workspace's context, previewed (AGT-020). */
export interface AgentCommandPreview {
  /** The line that would be typed, with this folder's file paths. */
  command: string;
  /** MCP servers handed over, the code map first. */
  servers: string[];
  /** Left out because their credentials would be where others read them: Codex's command line,
   * Antigravity's file in the repository. */
  skipped_servers: string[];
  /** The folder that keeps an Antigravity console from being handed any server — one the
   * repository tracks, or one CoraFlow did not write; "" when nothing does (AGT-018). */
  servers_blocked: string;
  instructions: boolean;
  /** There are instructions, but this shell cannot hand them to Codex. */
  instructions_skipped: boolean;
  skills: string[];
  /** The workspace's context folders, granted or left out (AGT-028). */
  context_folders: AgentPreviewFolder[];
  /** The workspace's protected commands the console is held to, as patterns (AGT-030). */
  protected_commands: string[];
  /** Its settings ask the person before one runs; false when the console is only told. */
  protected_enforced: boolean;
}

/** One context folder as a console would get it. */
export interface AgentPreviewFolder {
  path: string;
  writable: boolean;
  /** The console's settings refuse an edit in it; false when only its instructions say so. */
  protected: boolean;
  /** Why the console does not get it; "" when it does. */
  skipped: "" | "missing" | "inside";
}

/** A session as `list_terminals` and the `terminal:state` event report it. */
export interface TerminalStatus {
  id: string;
  state: TerminalState;
  /** Set by the program with OSC 0/2; "" until one does. */
  title: string;
  /** The directory it opened in, then wherever OSC 7 says it went. */
  cwd: string;
  /** What it was opened to run; "" for a plain shell. */
  command: string;
  /** The last command's code, when the shell integration reported one. */
  exit_code: number | null;
  shell_integration: boolean;
  /** Unix milliseconds. */
  started_at: number;
  /** Unix milliseconds; 0 before any output. */
  last_output_at: number;
  /** The state is what the agent itself reported, not what its output suggests (AGT-021). */
  exact: boolean;
  /** Why an agent that reports its state needs the person; "" when it does not. */
  asking: "" | "permission" | "input";
  /** The tool a permission is asked for; "" when the agent did not say. */
  asking_tool: string;
  /** The agent's own id for its conversation; "" until it reports one. */
  agent_session: string;
  /** What the agent said of its task through its tools (AGT-022): `done`, or "". */
  declared: "" | "done";
  /** What it said along with that, or with a question or a notice; "" when nothing. */
  note: string;
  /** The permission mode the agent last reported (AGT-050): `default`, `acceptEdits`, `plan`, `auto`, `bypassPermissions`…; "" when none. */
  permission_mode: string;
  /** How full its conversation is (AGT-049); null until its agent reports it. */
  context: AgentContextUsage | null;
  /** A menu the agent shows inside its turn — a permission, its question, an MCP form: a prompt
   * typed now would land in it, so the composer queues instead (AGT-056). */
  dialog: boolean;
}

/** One `git worktree list` entry, as the agents view shows it (GIT-051). */
export interface Worktree {
  path: string;
  /** Short name; "" when detached. */
  branch: string;
  head: string;
  /** The repository's own checkout — always first, never removable. */
  main: boolean;
  /** Created by CoraFlow, under its own directory. */
  managed: boolean;
  /** Commits on the branch not on the main checkout's HEAD. */
  ahead: number;
  /** Commits on the main checkout's HEAD not on the branch. */
  behind: number;
  /** Uncommitted paths, untracked included. */
  changed: number;
  /** Its directory is gone. */
  prunable: boolean;
}

/**
 * Something the user asked an agent to do (23-agent-tasks.md). `status` is what is stored; whether
 * an `active` task is running or waiting on the person is read from its console.
 */
export interface AgentTask {
  /** "" for a task not saved yet. */
  id: string;
  workspace_id: string;
  /** null once the project is gone. */
  project_id: string | null;
  title: string;
  goal: string;
  status: "pending" | "active" | "review" | "done";
  /** The agents view's key for the console working on it; "" before it is started. */
  console_key: string;
  /** What the agent said when it called the task done. */
  result: string;
  created_at: string;
  updated_at: string;
  /** Read only: the task's latest unattended turn, null when it has had none (TASK-005). */
  run: AgentTaskRun | null;
  /** Read only: what all of its turns spent, as far as their engines said. */
  spent_tokens: number;
  spent_usd: number;
  /** Read only: the pipeline it is run through, "" for a single turn (TASK-009). */
  pipeline: string;
  /** Read only: where that pipeline stands; null before it starts. */
  progress: AgentTaskProgress | null;
  /** The race or team the task is one of; "" when it stands alone. */
  group_id: string;
  /** How the person chose to start it (TASK-033); `mode` is "" when its dialog was never filled in. */
  launch: AgentTaskLaunch;
}

/** What the task's dialog was left on (TASK-033). Kept with the task; the runner never reads it. */
export interface AgentTaskLaunch {
  mode: "" | "console" | "background";
  /** A console's preset, by id. */
  preset: string;
  /** In a worktree of its own, where that is a choice. */
  worktree: boolean;
  /** The pipeline's id; "" for a single turn. */
  pipeline: string;
  /** Stop a single agent's run at its plan (TASK-028). */
  approve_plan: boolean;
  who: "one" | "race" | "team";
  /** A race's contenders, in order; never null. */
  contenders: AgentContender[];
  /** Hold a team's plan to be read first (TASK-018). */
  review_plan: boolean;
  /** The workspace agent of a console or a single turn; "" for none. */
  agent: string;
  /**
   * The model of a console or a single turn, "" for the agent's own (TASK-030) — and what a
   * pipeline's steps and a team's parts work on when their own agent names none (TASK-034).
   */
  model: string;
  /** The reasoning effort that goes with it; "" for the engine's own default (TASK-034). */
  effort: string;
}

/** A launch kept under a name, for a workspace's tasks to be started from (TASK-033). */
export interface AgentLaunchTemplate {
  /** "" before it is saved; `builtin:<name>` for one that comes with the application. */
  id: string;
  name: string;
  launch: AgentTaskLaunch;
  /** One that is code (TASK-036): started from and kept under another name, never replaced or deleted. */
  builtin: boolean;
}

/** One thing a step needs the person to decide (TASK-022). */
export interface AgentTaskQuestion {
  question: string;
  /** The choices the step sees; empty when it is answered in words. */
  options: string[];
  /** The choice the step would take, and why in a line; "" when it has none. */
  recommended: string;
}

/** Where a task's pipeline stands (TASK-009). */
export interface AgentTaskProgress {
  /** The step it is on, or stopped at. */
  step: string;
  /** From 1. */
  step_index: number;
  steps: number;
  /** Which try at the step this is, from 1. */
  attempt: number;
  dispatches: number;
  /**
   * `paused` is waiting for the engine's quota: it goes on by itself at `resume_at` (TASK-016).
   * `planned` is a team's plan waiting to be read before its parts start (TASK-018).
   */
  state: "running" | "paused" | "done" | "halted" | "planned";
  /** Why it halted or paused. */
  note: string;
  /** ISO time a paused pipeline goes on at; null in any other state. */
  resume_at: string | null;
  /** What the run's context steps left uncommitted in their folders, in the order they ran. */
  updated: AgentFolderUpdate[];
  /** How many times the step has stopped to ask the person in this run (TASK-022). */
  asks: number;
  /** What the step asked when the run halted for an answer (TASK-041); empty in any other state. */
  questions: AgentTaskQuestion[];
  /** How the run's last review read, by its counts (TASK-024); null until a review step answered. */
  review: AgentReviewTally | null;
  /**
   * What a halted run waits for besides an answer: `plan` is its plan, to be approved (TASK-028);
   * `refused` is a step that was refused something, to be allowed and repeated or gone on without
   * (TASK-044).
   */
  awaiting: "" | "plan" | "refused";
  /** The run was started to stop after each plan. */
  approve_plan: boolean;
  /**
   * What the run was started with (TASK-034): what its steps work on where their own agent names
   * none, kept so a run gone on with works on the same. "" for as routed and the engine's own.
   */
  provider: string;
  model: string;
  effort: string;
}

/** A reviewer's verdict by its counts: what a card says at a glance. */
export interface AgentReviewTally {
  verdict: string;
  must: number;
  should: number;
  nit: number;
}

/** Who runs one copy of a raced task: "" is as routed (TASK-012). */
export interface AgentContender {
  provider: string;
  model: string;
  /** The reasoning effort it is asked for; "" for the engine's own default (TASK-034). */
  effort: string;
}

/** One contender in a race's comparison (TASK-013). */
export interface AgentRaceStanding {
  task_id: string;
  title: string;
  /** Its work reached review; only those are ranked. */
  finished: boolean;
  /** false when the project has no verification command, or the contender did not finish. */
  check_ran: boolean;
  check_passed: boolean;
  size: { files: number; added: number; removed: number };
  spent_usd: number;
  /** 1 is best; 0 is unranked. */
  rank: number;
  reason: string;
  /** The letter the judge knew it by, which its reasons use; "" when the judge was not shown it. */
  label: string;
}

/** A race's contenders, side by side (TASK-013). */
export interface AgentRace {
  group_id: string;
  standings: AgentRaceStanding[];
  /** The task ranked first; "" when nobody was ranked. */
  winner: string;
  summary: string;
  /** Why there is no ranking, when there is none. */
  judge_note: string;
  compared_at: string;
}

/** A part of a team's plan and where it stands (TASK-015). */
export interface AgentTeamItem {
  id: string;
  role: string;
  title: string;
  goal: string;
  depends_on: string[];
  /** The task working on it; "" before it starts. */
  task_id: string;
  state: "waiting" | "running" | "merged" | "failed" | "conflict";
  /** Why it failed, or what it conflicted on. */
  note: string;
}

/** A lead's plan being carried out (TASK-014). */
export interface AgentTeam {
  group_id: string;
  /** The task the team was started from: its card on the board. */
  task_id: string;
  repo: string;
  /** The integration branch every finished part is merged into; "" before the plan. */
  branch: string;
  pipeline: string;
  items: AgentTeamItem[];
  /** `planned` is a plan waiting to be read, and changed, before its parts start (TASK-018). */
  state: "planning" | "planned" | "running" | "done" | "halted";
  note: string;
  summary: string;
  /** Whether the plan waits for the person before its parts start. */
  review_plan: boolean;
  /** What the team was started with: its lead's and parts', where their own agent names none (TASK-034). */
  provider: string;
  model: string;
  effort: string;
  /** How many context steps the pipeline ends with, run once when every part is in (TASK-020). */
  closing_steps: number;
  /** What the ones that ran left in their folders; never null. */
  closing: AgentFolderUpdate[];
}

/** A plan as it is written back while it waits to be reviewed (TASK-018). */
export interface AgentTeamPlan {
  items: Pick<AgentTeamItem, "id" | "role" | "title" | "goal" | "depends_on">[];
  summary: string;
}

/** A way of doing a task in steps, each an unattended turn (TASK-009). */
export interface AgentPipeline {
  /** "" before it is saved. */
  id: string;
  name: string;
  steps: AgentPipelineStep[];
  /** 0 is no bound of that kind. */
  max_minutes: number;
  max_usd: number;
  /** The ones that are code: run and duplicated, never changed (TASK-017). */
  builtin: boolean;
}

/** One turn of a pipeline (TASK-009). */
export interface AgentPipelineStep {
  id: string;
  /** `context` updates a context folder after the work, leaving its changes uncommitted (TASK-020). */
  kind: "work" | "plan" | "review" | "context";
  /** Who does it: a built-in role or a workspace agent's (TASK-011). */
  role: string;
  /** Run the project's verification command after a step that writes. */
  check: boolean;
  /** The step the work goes back to when this one does not pass; "" is this very step. */
  on_fail: string;
  retries: number;
  /** A context step's alone: the context folder it updates, by its path, and what to do there. */
  folder: string;
  prompt: string;
  /** A plan or work step's alone: it may stop the pipeline to ask the person (TASK-022). */
  ask: boolean;
  /** A plan or work step's alone: the earlier step it may object to, with evidence; "" is none (TASK-023). */
  object_to: string;
}

/** What a context step left uncommitted in the folder it updated (TASK-020). */
export interface AgentFolderUpdate {
  step: string;
  folder: string;
  files: { path: string; added: number; removed: number }[];
  /** The step's own account of what it did there. */
  summary: string;
}

/** One unattended turn of an agent on a task (TASK-005). */
export interface AgentTaskRun {
  id: string;
  task_id: string;
  state: "queued" | "running" | "done" | "failed" | "stopped";
  /** The pipeline step it belonged to; "" outside a pipeline. */
  step: string;
  provider: string;
  model: string;
  /** The reasoning effort its engine was handed; "" for the engine's own default (TASK-034). */
  effort: string;
  /** The engine's conversation, to continue it from. */
  session_id: string;
  repo_path: string;
  /** Where the agent worked: a worktree of its own, or the project's folder. */
  work_path: string;
  /** The worktree's branch; "" when it ran in the project's folder. */
  branch: string;
  /** The commit the worktree was made from; "" in the project's folder. */
  base: string;
  prompt: string;
  /**
   * What the person said that began the turn (TASK-041): their answers, the changes they asked of
   * a plan, what they wrote on going on. "" for a turn the run began by itself, and for every turn
   * from before 3.39.0.
   */
  message: string;
  text: string;
  error: string;
  /** null when the engine reported no usage. */
  billed_tokens: number | null;
  cached_tokens: number | null;
  cost_usd: number | null;
  /** What the turn did (TASK-029); null when the engine named no tool call, and while it runs. */
  activity: AgentTaskActivity | null;
  started_at: string;
  ended_at: string;
}

/** A finished turn's summary: the tools it called and where it read. */
export interface AgentTaskActivity {
  /** Most called first. */
  tools: { name: string; count: number }[];
  /** Where the turn worked, then each context folder it could reach — unread ones included — then elsewhere. */
  reads: AgentTaskReadGroup[];
  /** What the turn asked to do and was refused, each once (TASK-040); empty when nothing was. */
  refused: AgentTaskRefusal[];
  /** How many files a turn that was only to read left in its worktree, which were removed (TASK-039). */
  undone: number;
}

/** One thing a turn was refused: the tool, and the command, address, search or file it was for. */
export interface AgentTaskRefusal {
  tool: string;
  what: string;
  /** The command asked to run outside the engine's sandbox (TASK-044); false on a turn kept before 3.40. */
  outside: boolean;
}

export interface AgentTaskReadGroup {
  /** The folder; "" for `elsewhere`. */
  root: string;
  kind: "work" | "context" | "elsewhere";
  files: number;
}

/** A change that makes a check pass without the work being right (AGT-023). */
export interface AgentWorkFlag {
  kind:
    | "test_deleted"
    | "test_removed"
    | "test_skipped"
    | "check_silenced"
    // About where the change is, whatever it says: always the whole file, `line` 0.
    | "hook_changed"
    | "agent_config_changed"
    | "dependencies_changed";
  file: string;
  /** On the new side of the file; 0 when the flag is about a line that is gone or the whole file. */
  line: number;
  /** The line of code it is about; "" for a deleted file. */
  detail: string;
}

/** What checking an agent's worktree found (AGT-023). */
export interface AgentWorkReport {
  /** null when the project has no verification command. */
  verification: { command: string; passed: boolean; output: string } | null;
  flags: AgentWorkFlag[];
}

/** A checkout as one turn of its agent began (AGT-027). */
export interface AgentTurn {
  id: string;
  /** Seconds since the epoch. */
  created_at: number;
  /** The paths going back to it would change right now. */
  changed_paths: string[];
}

/** A session's retained output and the stream offset it ends at (AGT-002). */
export interface TerminalSnapshot {
  data: string;
  end: number;
  /** The PTY's size, which the output was laid out for: replay at it, then fit (AGT-002). */
  cols: number;
  rows: number;
}

/** How full an agent console's conversation is, as its agent last reported it (AGT-049). */
export interface AgentContextUsage {
  /** The context window, in tokens. */
  window: number;
  /** What the last request put in it, in tokens. */
  used: number;
  /** `used` of `window`, 0–100. */
  percent: number;
  /** The model's display name, and the id `/model` takes. */
  model: string;
  model_id: string;
}

/** One past conversation of a folder (AGT-051). */
export interface AgentConversation {
  id: string;
  title: string;
  first_prompt: string;
  prompts: number;
  /** Unix milliseconds. */
  updated_at: number;
}
