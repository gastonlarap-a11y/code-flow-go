import { beforeEach, describe, expect, test, vi } from "vitest";
import type {
  BranchInfo,
  CommitFileInfo,
  FileDiffInfo,
  RepoStatusInfo,
  StashApplyOutcome,
} from "../types/domain";

/** A promise the test releases by hand, to hold one command in flight while another runs. */
function deferred<T>(): { promise: Promise<T>; release: (value: T) => void } {
  let release: (value: T) => void = () => {};
  const promise = new Promise<T>((resolve) => {
    release = resolve;
  });
  return { promise, release };
}

const branch = (name: string): BranchInfo => ({
  name,
  is_head: false,
  is_remote: false,
  upstream: null,
  ahead: 0,
  behind: 0,
  target: null,
});

const fileDiff = (path: string): FileDiffInfo => ({
  old_path: path,
  new_path: path,
  status: "modified",
  hunks: [],
});

/** A working tree holding exactly these unstaged paths, and nothing else. */
const statusWith = (paths: string[]): RepoStatusInfo => ({
  staged: [],
  unstaged: paths.map((path) => ({ path, status: "modified" })),
  untracked: [],
  conflicted: [],
  current_branch: "feature",
  is_detached: false,
});

const commitFile = (path: string): CommitFileInfo => ({
  old_path: path,
  new_path: path,
  status: "modified",
});

// The sidecar is the only thing this store talks to, so mocking `lib/ipc/commands` is what makes
// it testable at all under `environment: "node"` — the real module reaches `window.coraflow`
// through `lib/bridge/host`, and there is no `window` here. Every command is a `vi.fn()` so a test
// can decide per case which ones resolve and which reject.
vi.mock("../lib/ipc/commands", () => {
  const ok = <T>(value: T) => vi.fn(() => Promise.resolve(value));

  return {
    // Answered first by `setRepoPath`, before any of the reads below (GIT-039).
    isGitRepo: ok(true),
    getStatus: ok(null),
    getWorkingDiff: ok([]),
    getStagedDiff: ok([]),
    listBranches: ok([]),
    listCommits: ok([]),
    listUnpushedCommits: ok([]),
    listStashes: ok([]),
    listRemotes: ok([]),
    isMerging: ok(false),
    listConflicts: ok([]),
    landedConflicts: ok({ pending: false, branch: "" }),
    getCommitDiff: ok([]),
    listCommitFiles: ok([]),
    getCommitFileDiff: ok([]),
    checkoutLocalBranch: ok(undefined),
    stashSave: ok(undefined),
    stashApply: ok<StashApplyOutcome>("applied"),
    stashPop: ok<StashApplyOutcome>("applied"),
    stashDrop: ok(undefined),
    gitFetch: ok(undefined),
    gitFetchUnattended: ok(undefined),
    gitLastFetch: ok<{ at: string | null }>({ at: null }),
    gitPull: ok(undefined),
    gitPush: ok(undefined),
  };
});

// The blocked-checkout offer is a real dialog. The tests drive the answer directly rather than
// rendering one: `confirmAnswer` for the yes/no dialogs, `choiceAnswer` for the three-way one
// (`null` is a cancel).
let confirmAnswer = false;
let choiceAnswer: string | null = null;
const told: string[] = [];
vi.mock("./confirmStore", () => ({
  confirmAction: () => Promise.resolve(confirmAnswer),
  chooseAction: () => Promise.resolve(choiceAnswer),
  // An acknowledgement, not a question — the assertion is that it was raised at all.
  tellUser: (message: string) => {
    told.push(message);
    return Promise.resolve();
  },
}));

// Toasts are a UI side effect; the assertion is that a failure reaches one, not what it renders.
// The informational ones are collected separately: several outcomes here are *not* failures, and
// what they say is the whole point of them.
const toasts: string[] = [];
const infoToasts: string[] = [];
vi.mock("./toastStore", () => ({
  pushErrorToast: (message: string) => toasts.push(message),
  useToastStore: { getState: () => ({ pushToast: (message: string) => infoToasts.push(message) }) },
}));

const api = vi.mocked(await import("../lib/ipc/commands"));
const { useRepoStore } = await import("./repoStore");
const { usePreferencesStore } = await import("./preferencesStore");
const { useWorkspaceStore } = await import("./workspaceStore");
const { wantsFetchOnOpen } = await import("../lib/lastFetch");

const initial = useRepoStore.getState();

beforeEach(() => {
  toasts.length = 0;
  infoToasts.length = 0;
  told.length = 0;
  confirmAnswer = false;
  choiceAnswer = null;
  // `reset`, not `clear`. Clearing wipes recorded calls but leaves implementations in place, so the
  // standing rejection installed by "even when every command fails" outlived its own test and every
  // case after it saw the whole sidecar refusing — which no assertion caught until one of them
  // depended on a command's default. Resetting puts each `vi.fn(impl)` back to the factory's value.
  vi.resetAllMocks();
  useRepoStore.setState(initial, true);
});

describe("a project that is not a git repository", () => {
  test("no git command is called at all", async () => {
    // GIT-039, and the reason the whole gate exists: a project is any folder the user picked, and
    // each of these seven reads opens a repository — so on a plain folder every one of them threw
    // and raised its own error toast, over a sidebar left on its skeleton.
    api.isGitRepo.mockResolvedValue(false);

    await useRepoStore.getState().setRepoPath("/some/plain/folder");

    expect(api.isGitRepo).toHaveBeenCalledWith("/some/plain/folder");
    for (const command of [
      api.getStatus,
      api.listBranches,
      api.listCommits,
      api.listUnpushedCommits,
      api.listStashes,
      api.listRemotes,
      api.isMerging,
    ]) {
      expect(command).not.toHaveBeenCalled();
    }
    expect(toasts).toEqual([]);
    expect(useRepoStore.getState().isGitRepo).toBe(false);
    // The flag the sidebar's skeleton hangs off has to come down here too, or the folder looks
    // like it is still loading forever.
    expect(useRepoStore.getState().projectLoading).toBe(false);
  });

  test("a repository still refreshes normally", async () => {
    await useRepoStore.getState().setRepoPath("/repo/a");

    expect(useRepoStore.getState().isGitRepo).toBe(true);
    expect(api.getStatus).toHaveBeenCalledWith("/repo/a");
  });

  test("a sidecar that cannot answer is treated as a repository", async () => {
    // Assuming "not a repo" on failure would hide the history views from someone whose repository
    // is fine. The reads that follow report their own failures where they happen.
    api.isGitRepo.mockRejectedValue(new Error("core is down"));

    await useRepoStore.getState().setRepoPath("/repo/a");

    expect(useRepoStore.getState().isGitRepo).toBe(true);
    expect(api.getStatus).toHaveBeenCalled();
  });

  test("a switch that lands while the check is in flight does not write the stale answer", async () => {
    // Same race `setRepoPath` already guards for its refreshes: the check is a round trip, and the
    // user can pick another project inside it.
    const check = deferred<boolean>();
    api.isGitRepo.mockReturnValueOnce(check.promise);

    const toPlainFolder = useRepoStore.getState().setRepoPath("/some/plain/folder");
    await useRepoStore.getState().setRepoPath("/repo/a");
    check.release(false);
    await toPlainFolder;

    expect(useRepoStore.getState().repoPath).toBe("/repo/a");
    expect(useRepoStore.getState().isGitRepo).toBe(true);
  });
});

describe("a folder the system will not open (XLANG-021)", () => {
  const refusal = (path: string) => new Error(`FOLDER_ACCESS_DENIED: ${path}`);

  test("keeps the git views listed, reads nothing more and raises no toast", async () => {
    // What macOS does to ~/Documents for an app whose privacy permission is missing or dropped.
    // Answering "not a repository" hid Changes and Graph from a repository that was fine.
    api.isGitRepo.mockRejectedValue(refusal("/Users/me/Documents/repo"));

    await useRepoStore.getState().setRepoPath("/Users/me/Documents/repo");

    const state = useRepoStore.getState();
    expect(state.accessDeniedPath).toBe("/Users/me/Documents/repo");
    expect(state.isGitRepo).toBeNull();
    expect(state.projectLoading).toBe(false);
    expect(api.getStatus).not.toHaveBeenCalled();
    expect(toasts).toEqual([]);
  });

  test("a refusal that starts mid-session is noted instead of toasted on every fetch", async () => {
    await useRepoStore.getState().setRepoPath("/repo/a");
    api.gitFetch.mockRejectedValue(refusal("/repo/a"));

    await useRepoStore.getState().fetch();

    expect(useRepoStore.getState().accessDeniedPath).toBe("/repo/a");
    expect(toasts).toEqual([]);
  });

  test("opening the project again clears it", async () => {
    api.isGitRepo.mockRejectedValueOnce(refusal("/repo/a"));
    await useRepoStore.getState().setRepoPath("/repo/a");
    expect(useRepoStore.getState().accessDeniedPath).toBe("/repo/a");

    api.isGitRepo.mockResolvedValue(true);
    await useRepoStore.getState().setRepoPath("/repo/a");

    expect(useRepoStore.getState().accessDeniedPath).toBeNull();
    expect(useRepoStore.getState().isGitRepo).toBe(true);
  });

  test("a refusal about another project is dropped, not pinned on this one", () => {
    useRepoStore.setState({ repoPath: "/repo/b" });

    expect(useRepoStore.getState().noteDeniedFolder(refusal("/repo/a"))).toBe(true);
    expect(useRepoStore.getState().accessDeniedPath).toBeNull();
    expect(useRepoStore.getState().noteDeniedFolder(new Error("something else"))).toBe(false);
  });
});

describe("a refresh that fails", () => {
  test("reports the failure and clears the loading flag", async () => {
    // The shape of the real bug: one broken remote, one rejected command, and the sidebar
    // skeleton stayed up until the project was closed and reopened. Persistent, not `Once`: a
    // refresh retries once before reporting failure (see the "transient refresh race" tests below),
    // so a one-off rejection alone would recover silently and never reach the toast this asserts.
    api.listRemotes.mockRejectedValue(new Error("no such remote"));

    await useRepoStore.getState().setRepoPath("/repo/a");

    expect(useRepoStore.getState().projectLoading).toBe(false);
    expect(toasts.some((t) => t.includes("no such remote"))).toBe(true);
  });

  test("does not stop the other refreshers from landing", async () => {
    api.listRemotes.mockRejectedValueOnce(new Error("no such remote"));
    api.listBranches.mockResolvedValueOnce([branch("main")]);

    await useRepoStore.getState().setRepoPath("/repo/a");

    expect(useRepoStore.getState().branches).toHaveLength(1);
  });

  test("leaves the loading flag clear even when every command fails", async () => {
    for (const command of Object.values(api)) {
      command.mockRejectedValue(new Error("the core stopped"));
    }

    await useRepoStore.getState().setRepoPath("/repo/a");

    expect(useRepoStore.getState().projectLoading).toBe(false);
  });
});

describe("a refresh that resolves after the repo changed", () => {
  test("does not overwrite the repo the user switched to", async () => {
    // Project A's branches resolve only once B has been selected. Before the guard, A's answer
    // landed on top of B's, silently, until something forced another refresh.
    const inFlight = deferred<BranchInfo[]>();
    // Keyed on the repo rather than on call order: `setRepoPath` now awaits `is_git_repo` before it
    // reaches this command (GIT-039), so "the first call" is no longer A's — with `…Once`, B took
    // the deferred promise and the switch to B never resolved.
    api.listBranches.mockImplementation((repoPath) =>
      repoPath === "/repo/a" ? inFlight.promise : Promise.resolve([branch("from-b")]),
    );

    const switchingToA = useRepoStore.getState().setRepoPath("/repo/a");

    await useRepoStore.getState().setRepoPath("/repo/b");

    inFlight.release([branch("from-a")]);
    await switchingToA;

    expect(useRepoStore.getState().repoPath).toBe("/repo/b");
    expect(useRepoStore.getState().branches).toEqual([branch("from-b")]);
  });
});

describe("pull() and a transient post-pull refresh race", () => {
  // The bug this covers: a user pulled successfully (clean fast-forward, files updated on disk),
  // and still saw a generic error toast — because one of refreshAll()'s seven read-only follow-ups
  // hit a transient failure right after the mutation and reported itself with the same bare,
  // unlabeled message a real pull failure would use.

  test("a sub-refresh that fails once recovers on retry, and nothing is reported as failed", async () => {
    api.listRemotes.mockRejectedValueOnce(new Error("EBUSY"));
    useRepoStore.setState({ repoPath: "/repo/a" });

    await useRepoStore.getState().pull();

    expect(api.gitPull).toHaveBeenCalledTimes(1);
    expect(api.listRemotes).toHaveBeenCalledTimes(2);
    expect(toasts).toHaveLength(0);
    expect(useRepoStore.getState().error).toBe(null);
  });

  test("a sub-refresh that keeps failing names the refresh, not the pull", async () => {
    api.listRemotes.mockRejectedValue(new Error("EBUSY"));
    useRepoStore.setState({ repoPath: "/repo/a" });

    await useRepoStore.getState().pull();

    expect(api.gitPull).toHaveBeenCalledTimes(1);
    expect(api.listRemotes).toHaveBeenCalledTimes(2);
    expect(toasts).toHaveLength(1);
    const [message] = toasts;
    expect(message).toContain("EBUSY");
    expect(message?.toLowerCase()).toContain("remote");
    expect(message?.toLowerCase()).not.toContain("pull failed");
  });

  test("pull() itself failing is still reported as the pull failing, unlabeled", async () => {
    api.gitPull.mockRejectedValueOnce(new Error("could not read from remote"));
    useRepoStore.setState({ repoPath: "/repo/a" });

    await useRepoStore.getState().pull();

    expect(toasts).toHaveLength(1);
    const [message] = toasts;
    expect(message).toContain("could not read from remote");
    expect(message?.toLowerCase()).not.toContain("refresh");
  });
});

// GIT-056. The bug this covers: a clone that had not fetched for two days showed the remote as it
// was two days before, said nothing about it, and a fetch reloaded the branches but not the graph.
describe("how old the picture of the remote is", () => {
  const origin = [{ name: "origin", url: "https://example.com/repo.git" }];
  const minutesAgo = (n: number) => new Date(Date.now() - n * 60_000).toISOString();
  /** Lets the fetch that opening starts, and is not awaited, run to its end. */
  const settled = () => vi.waitFor(() => expect(useRepoStore.getState().remoteOp).toBe(null));

  beforeEach(() => {
    usePreferencesStore.setState({ fetchOnOpen: true });
    useWorkspaceStore.setState({ projectsByWorkspace: {} });
  });

  test("opening a repository whose last fetch is old fetches it once, without asking, and reloads the graph", async () => {
    api.listRemotes.mockResolvedValue(origin);
    api.gitLastFetch.mockResolvedValueOnce({ at: minutesAgo(60 * 48) }).mockResolvedValue({ at: minutesAgo(0) });

    await useRepoStore.getState().setRepoPath("/repo/a");
    await vi.waitFor(() => expect(api.gitFetchUnattended).toHaveBeenCalledWith("/repo/a"));
    await settled();

    expect(api.gitFetchUnattended).toHaveBeenCalledTimes(1);
    expect(api.gitFetch).not.toHaveBeenCalled();
    // Once for opening, once for what the fetch brought.
    expect(api.listCommits).toHaveBeenCalledTimes(2);
    expect(api.listBranches).toHaveBeenCalledTimes(2);
    expect(wantsFetchOnOpen(useRepoStore.getState().lastFetchAt, Date.now())).toBe(false);
    expect(toasts).toEqual([]);
  });

  test.each([
    ["its last fetch is recent", { at: minutesAgo(3) }, origin, true],
    ["it has no origin", { at: null }, [{ name: "upstream", url: "x" }], true],
    ["the preference is off", { at: null }, origin, false],
  ])("opening a repository does not fetch when %s", async (_case, last, remotes, preference) => {
    usePreferencesStore.setState({ fetchOnOpen: preference });
    api.listRemotes.mockResolvedValue(remotes);
    api.gitLastFetch.mockResolvedValue(last);

    await useRepoStore.getState().setRepoPath("/repo/a");
    await settled();

    expect(api.gitFetchUnattended).not.toHaveBeenCalled();
    expect(useRepoStore.getState().lastFetchAt).toBe(last.at);
  });

  test.each([
    ["never", true, 0],
    ["always", false, 1],
  ] as const)("a project that says %s is obeyed whatever the setting says", async (mode, setting, fetches) => {
    usePreferencesStore.setState({ fetchOnOpen: setting });
    useWorkspaceStore.setState({
      projectsByWorkspace: {
        w: [
          {
            id: "p",
            workspace_id: "w",
            name: "Repo",
            local_path: "/repo/a",
            remote_url: null,
            color: "#03a447",
            icon: "git-branch",
            ado_org: null,
            ado_project: null,
            ado_repo_id: null,
            github_owner: null,
            github_repo: null,
            github_host: null,
            sort_order: 0,
            created_at: "",
            fetch_on_open: mode,
          },
        ],
      },
    });
    api.listRemotes.mockResolvedValue(origin);

    await useRepoStore.getState().setRepoPath("/repo/a");
    await vi.waitFor(() => expect(api.gitFetchUnattended).toHaveBeenCalledTimes(fetches));
    await settled();

    expect(api.gitFetchUnattended).toHaveBeenCalledTimes(fetches);
  });

  test("the fetch made on opening fails without a toast, and says why on the store", async () => {
    api.listRemotes.mockResolvedValue(origin);
    api.gitFetchUnattended.mockRejectedValueOnce(new Error("could not read from remote"));

    await useRepoStore.getState().setRepoPath("/repo/a");
    await vi.waitFor(() => expect(useRepoStore.getState().fetchOnOpenError).toContain("could not read from remote"));

    expect(toasts).toEqual([]);
    expect(useRepoStore.getState().error).toBe(null);
    expect(useRepoStore.getState().remoteOp).toBe(null);
  });

  test("a fetch the person asks for reloads the graph and forgets the earlier failure", async () => {
    useRepoStore.setState({ repoPath: "/repo/a", fetchOnOpenError: "could not read from remote" });
    api.gitLastFetch.mockResolvedValue({ at: minutesAgo(0) });

    await useRepoStore.getState().fetch();

    expect(api.gitFetch).toHaveBeenCalledWith("/repo/a");
    expect(api.listBranches).toHaveBeenCalledTimes(1);
    expect(api.listCommits).toHaveBeenCalledTimes(1);
    expect(api.listUnpushedCommits).toHaveBeenCalledTimes(1);
    expect(useRepoStore.getState().fetchOnOpenError).toBe(null);
    expect(useRepoStore.getState().lastFetchAt).not.toBe(null);
  });

  test("not knowing when the last fetch was is not an error", async () => {
    api.gitLastFetch.mockRejectedValue(new Error("boom"));

    await useRepoStore.getState().setRepoPath("/repo/a");
    await settled();

    expect(toasts).toEqual([]);
    expect(useRepoStore.getState().lastFetchAt).toBe(null);
  });
});

describe("selecting a commit", () => {
  test("reports a failure rather than rejecting into nowhere", async () => {
    // Its callers invoke it as a bare onClick, so a rejection here had nothing to catch it.
    api.listCommitFiles.mockRejectedValueOnce(new Error("bad object"));

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().selectCommit("deadbeef");

    expect(toasts.some((t) => t.includes("bad object"))).toBe(true);
    // The row stays expanded on a failure, so its spinner has to come down with it.
    expect(useRepoStore.getState().commitFilesLoading).toBe(false);
  });

  test("expands without fetching any diff", async () => {
    api.listCommitFiles.mockResolvedValueOnce([commitFile("first.ts")]);

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().selectCommit("commit-1");

    expect(useRepoStore.getState().commitFiles).toEqual([commitFile("first.ts")]);
    // The whole point of GIT-035: expanding a commit costs a file list, not its content.
    expect(api.getCommitFileDiff).not.toHaveBeenCalled();
  });

  test("drops a file list whose commit is no longer selected", async () => {
    const inFlight = deferred<CommitFileInfo[]>();
    api.listCommitFiles.mockImplementationOnce(() => inFlight.promise);

    useRepoStore.setState({ repoPath: "/repo/a" });
    const first = useRepoStore.getState().selectCommit("commit-1");

    api.listCommitFiles.mockResolvedValueOnce([commitFile("second.ts")]);
    await useRepoStore.getState().selectCommit("commit-2");

    inFlight.release([commitFile("first.ts")]);
    await first;

    expect(useRepoStore.getState().commitFiles).toEqual([commitFile("second.ts")]);
  });
});

describe("selecting a file inside a commit", () => {
  test("asks for that file's diff, old path included", async () => {
    useRepoStore.setState({ repoPath: "/repo/a", selectedCommitId: "commit-1" });
    await useRepoStore.getState().selectCommitFile({
      old_path: "was.ts",
      new_path: "now.ts",
      status: "renamed",
    });

    // `oldPath` is what stops a rename from arriving as a wholly-new file — see GIT-035.
    expect(api.getCommitFileDiff).toHaveBeenCalledWith("/repo/a", "commit-1", "now.ts", "was.ts");
    expect(useRepoStore.getState().selectedCommitFile).toBe("now.ts");
  });

  test("drops a diff whose file is no longer selected", async () => {
    const inFlight = deferred<FileDiffInfo[]>();
    api.getCommitFileDiff.mockImplementationOnce(() => inFlight.promise);

    useRepoStore.setState({ repoPath: "/repo/a", selectedCommitId: "commit-1" });
    const first = useRepoStore.getState().selectCommitFile(commitFile("first.ts"));

    api.getCommitFileDiff.mockResolvedValueOnce([fileDiff("second.ts")]);
    await useRepoStore.getState().selectCommitFile(commitFile("second.ts"));

    inFlight.release([fileDiff("first.ts")]);
    await first;

    expect(useRepoStore.getState().commitFileDiff).toEqual([fileDiff("second.ts")]);
  });

  test("clears the open file when the commit collapses", async () => {
    useRepoStore.setState({ repoPath: "/repo/a", selectedCommitId: "commit-1" });
    await useRepoStore.getState().selectCommitFile(commitFile("first.ts"));

    await useRepoStore.getState().selectCommit(null);

    expect(useRepoStore.getState().selectedCommitFile).toBeNull();
    expect(useRepoStore.getState().commitFileDiff).toEqual([]);
  });
});

/**
 * `CHECKOUT_CONFLICT: ` is `XLANG-002`, mirroring `CHECKOUT_CONFLICT_PREFIX` in `Branches.cs`. It
 * marks the one checkout failure that has a way out, and it is matched here by text: rename it on
 * the sidecar and this store stops offering the stash-and-retry, silently degrading to "checkout
 * failed" for the case it was built to rescue.
 */
describe("a checkout blocked by uncommitted work", () => {
  test("parks the work in a stash and retries when that is the answer", async () => {
    choiceAnswer = "stash";
    api.checkoutLocalBranch.mockRejectedValueOnce(
      new Error("CHECKOUT_CONFLICT: your local changes would be overwritten"),
    );

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(api.stashSave).toHaveBeenCalledOnce();
    // Twice: the attempt that hit the conflict, and the retry after stashing.
    expect(api.checkoutLocalBranch).toHaveBeenCalledTimes(2);
    // Parking means parking: the stash stays put.
    expect(api.stashPop).not.toHaveBeenCalled();
    expect(useRepoStore.getState().error).toBe(null);
  });

  test("carrying the work stashes, switches and applies it, in that order", async () => {
    choiceAnswer = "carry";
    const order: string[] = [];
    api.checkoutLocalBranch
      .mockRejectedValueOnce(new Error("CHECKOUT_CONFLICT: your local changes would be overwritten"))
      .mockImplementationOnce(() => {
        order.push("checkout");
        return Promise.resolve();
      });
    api.stashSave.mockImplementationOnce(() => {
      order.push("stash");
      return Promise.resolve();
    });
    api.stashApply.mockImplementationOnce(() => {
      order.push("apply");
      return Promise.resolve("applied");
    });

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(order).toEqual(["stash", "checkout", "apply"]);
    expect(useRepoStore.getState().error).toBe(null);
  });

  test("the backup stash survives a clean carry", async () => {
    // The bug that cost a day's work: pop deletes the entry the moment it applies, and when the
    // destination already has that content it deletes it having brought nothing across.
    choiceAnswer = "carry";
    api.checkoutLocalBranch.mockRejectedValueOnce(
      new Error("CHECKOUT_CONFLICT: your local changes would be overwritten"),
    );
    api.stashApply.mockResolvedValueOnce("applied");

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(api.stashPop).not.toHaveBeenCalled();
    expect(api.stashDrop).not.toHaveBeenCalled();
  });

  test("an apply that brings nothing across is explained, not toasted away", async () => {
    // The destination already had that content: the Changes panel ends up empty, which reads as
    // lost work unless something says otherwise — and a toast that fades in five seconds did not.
    choiceAnswer = "carry";
    api.checkoutLocalBranch.mockRejectedValueOnce(
      new Error("CHECKOUT_CONFLICT: your local changes would be overwritten"),
    );
    api.stashApply.mockResolvedValueOnce("applied");
    api.getStatus.mockResolvedValue(statusWith([]));

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(told.some((message) => message.includes("nothing to bring over"))).toBe(true);
    expect(useRepoStore.getState().error).toBe(null);
  });

  test("an apply that does bring changes across is reported as the win it is", async () => {
    choiceAnswer = "carry";
    api.checkoutLocalBranch.mockRejectedValueOnce(
      new Error("CHECKOUT_CONFLICT: your local changes would be overwritten"),
    );
    api.stashApply.mockResolvedValueOnce("applied");
    api.getStatus.mockResolvedValue(statusWith(["deploy/deploy.ts"]));

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(infoToasts.some((t) => t.includes("came along"))).toBe(true);
  });

  test("an apply that conflicts is an outcome, not a failure", async () => {
    // GIT-015: the stash survives and the conflict UI takes over, so reporting an error here
    // would be telling the user something broke when the recovery path is working as designed.
    choiceAnswer = "carry";
    api.checkoutLocalBranch.mockRejectedValueOnce(
      new Error("CHECKOUT_CONFLICT: your local changes would be overwritten"),
    );
    api.stashApply.mockResolvedValueOnce("conflicts");

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(useRepoStore.getState().error).toBe(null);
  });

  test("cancelling is not a failure", async () => {
    // It used to re-throw the original error, so declining an offer looked like a broken checkout.
    choiceAnswer = null;
    api.checkoutLocalBranch.mockRejectedValueOnce(
      new Error("CHECKOUT_CONFLICT: your local changes would be overwritten"),
    );

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(api.stashSave).not.toHaveBeenCalled();
    expect(useRepoStore.getState().error).toBe(null);
    expect(toasts).toEqual([]);
  });

  test("cancelling puts the view back, since the checkout cleared it before asking", async () => {
    // The half the test above missed, and it looked far worse than a failure would have: the branch
    // list emptied and the breadcrumb showed `-` where the branch goes. Nothing was wrong with the
    // repository — the store is wiped in anticipation of the checkout, and declining used to return
    // straight past the refresh that fills it back in.
    choiceAnswer = null;
    api.checkoutLocalBranch.mockRejectedValueOnce(
      new Error("CHECKOUT_CONFLICT: your local changes would be overwritten"),
    );
    api.getStatus.mockResolvedValue(statusWith(["src/a.ts"]));

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(useRepoStore.getState().status).not.toBeNull();
    // The branch list is the half that was visible: `listBranches` is what refills it.
    expect(api.listBranches).toHaveBeenCalled();
  });

  test("any other checkout failure is never offered a stash", async () => {
    choiceAnswer = "carry";
    api.checkoutLocalBranch.mockRejectedValueOnce(new Error("pathspec 'feature' did not match"));

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(api.stashSave).not.toHaveBeenCalled();
    expect(api.checkoutLocalBranch).toHaveBeenCalledOnce();
    expect(useRepoStore.getState().error).toContain("pathspec");
  });

  test("the busy flags are released whichever way it ends", async () => {
    api.checkoutLocalBranch.mockRejectedValueOnce(new Error("CHECKOUT_CONFLICT: blocked"));

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().checkoutBranch("feature");

    expect(useRepoStore.getState().busy).toBe(false);
    expect(useRepoStore.getState().checkingOutBranch).toBe(null);
  });
});

describe("a read that belongs to the branch being left", () => {
  test("never lands after the checkout that replaced it", async () => {
    // The flicker, reproduced without a DOM: `RepoWatcher` fires while a checkout is still writing
    // files, `App.tsx` answers with a refresh, and that read of the outgoing branch used to resolve
    // last and win — showing the old branch's files for a beat on the new one.
    const inFlight = deferred<RepoStatusInfo>();
    api.getStatus.mockImplementationOnce(() => inFlight.promise);

    useRepoStore.setState({ repoPath: "/repo/a" });
    const stale = useRepoStore.getState().refreshStatus();

    // The checkout starts and finishes while that read is still out.
    await useRepoStore.getState().checkoutBranch("feature");

    inFlight.release(statusWith(["left-behind.ts"]));
    await stale;

    expect(useRepoStore.getState().status?.unstaged ?? []).toEqual([]);
  });
});

describe("conflicts outside a merge", () => {
  test("are read even when nothing is merging", async () => {
    // `is_merging` is MERGE_HEAD and nothing else, while `list_conflicts` reads the index — and a
    // stash that would not apply marks the index without ever writing MERGE_HEAD. Gating the read
    // on `merging` is what left a working tree full of conflict markers with no UI to resolve them.
    api.isMerging.mockResolvedValueOnce(false);
    api.listConflicts.mockResolvedValueOnce([{ path: "src/api/manga.ts" }]);

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().refreshMergeState();

    expect(useRepoStore.getState().merging).toBe(false);
    expect(useRepoStore.getState().conflicts).toEqual([{ path: "src/api/manga.ts" }]);
    expect(useRepoStore.getState().landedFrom).toBeNull();
  });

  test("say when a landing left them, and from which branch (GIT-057)", async () => {
    api.isMerging.mockResolvedValueOnce(false);
    api.listConflicts.mockResolvedValueOnce([{ path: "README.md" }]);
    api.landedConflicts.mockResolvedValueOnce({ pending: true, branch: "agent/two" });

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().refreshMergeState();

    expect(useRepoStore.getState().landedFrom).toBe("agent/two");

    // Resolved: the next read finds none — and still asks, which is what removes the landing's note.
    api.landedConflicts.mockClear();
    await useRepoStore.getState().refreshMergeState();
    expect(useRepoStore.getState().landedFrom).toBeNull();
    expect(api.landedConflicts).toHaveBeenCalledWith("/repo/a");
  });

  test("of a merge in progress are the merge's, and no landing is asked about", async () => {
    api.isMerging.mockResolvedValueOnce(true);
    api.listConflicts.mockResolvedValueOnce([{ path: "README.md" }]);
    api.landedConflicts.mockClear();

    useRepoStore.setState({ repoPath: "/repo/a" });
    await useRepoStore.getState().refreshMergeState();

    expect(useRepoStore.getState().landedFrom).toBeNull();
    expect(api.landedConflicts).not.toHaveBeenCalled();
  });
});
