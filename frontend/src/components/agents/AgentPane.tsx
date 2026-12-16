import { Suspense, useState } from "react";
import { GitBranch, GitMerge, Link2, Maximize2, Minimize2, Play, RotateCw, UserCog, X } from "lucide-react";
import { takesRepoContext } from "../../lib/agents/context";
import { ConsoleAgentDialog } from "./ConsoleAgentDialog";
import { StopSquare } from "../../lib/ui/icons";
import { lazyRetry } from "../../lib/lazyRetry";
import { displayState, stateLabel, withNote } from "../../lib/agents/status";
import { closeConsole } from "../../lib/agents/worktreeEnd";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import { confirmAction } from "../../state/confirmStore";
import { pushErrorToast } from "../../state/toastStore";
import { IconButton } from "../common/IconButton";
import { Button } from "../common/Button";
import { Tooltip } from "../common/Tooltip";
import { StateDot } from "./StateDot";
import { WorktreeFollowBadge } from "./WorktreeFollowBadge";
import { AgentPrompt } from "./AgentPrompt";

// xterm, its addons and their CSS load with the first console, not with the app.
const AgentTerminal = lazyRetry(() => import("./AgentTerminal").then((m) => ({ default: m.AgentTerminal })));

/** One console in the grid: its header and either the live terminal or a way to start it. */
export function AgentPane({
  session,
  webgl,
  onReviewWorktree,
  onCloseHoldsWork,
}: {
  session: AgentSession;
  /** Whether its console draws with WebGL — decided by the view, under the context cap (AGT-015). */
  webgl: boolean;
  onReviewWorktree: (key: string) => void;
  /** The console was asked to close and its worktree holds work: the view opens its dialog on that (AGT-038). */
  onCloseHoldsWork: (key: string) => void;
}) {
  const t = useT();
  const status = useAgentsStore((s) => (session.sessionId ? s.statuses[session.sessionId] : undefined));
  const focused = useAgentsStore((s) => s.focusedKey === session.key);
  const maximized = useAgentsStore((s) => s.maximizedKey === session.key);
  const synced = useAgentsStore((s) => s.syncKeys.includes(session.key));
  const pendingRestart = useAgentsStore((s) => s.pendingRestarts[session.key]);
  const { focus, toggleMaximized, toggleSync, start, stop, rename, restartNow } = useAgentsStore.getState();
  const [renaming, setRenaming] = useState(false);
  const [draft, setDraft] = useState(session.title);
  const [starting, setStarting] = useState(false);
  // An agent's prompt travels with the context a console is handed (AGT-031): one launched
  // without it, or running a tool that takes none, has nobody to work as.
  const takesAgent = session.repoContext && !!session.workspaceId && takesRepoContext(session.command);
  const [choosingAgent, setChoosingAgent] = useState(false);

  const state = displayState(session.sessionId, status);
  const named = stateLabel(state, status);

  const run = async (action: () => Promise<void>) => {
    try {
      await action();
    } catch (error) {
      pushErrorToast(String(error));
    }
  };

  // No branch is left behind by closing (AGT-038): a worktree of its own with no work goes with the
  // console, and one that holds work is decided on in its dialog — nothing is closed until then.
  const close = async () => {
    if (session.sessionId && !(await confirmAction(t("agents.confirmClose", { title: session.title })))) return;
    await run(async () => {
      if ((await closeConsole(session)) === "holds_work") onCloseHoldsWork(session.key);
    });
  };

  return (
    <section
      aria-label={session.title}
      onMouseDown={() => focus(session.key)}
      className={`flex min-h-0 min-w-0 flex-col overflow-hidden rounded-lg border bg-[var(--cf-surface)] ${
        focused ? "border-[var(--cf-accent)]" : state === "attention" ? "border-[var(--cf-warning)]" : "border-[var(--cf-border)]"
      }`}
    >
      <header className="flex h-8 shrink-0 items-center gap-1.5 border-b border-[var(--cf-border)] px-2">
        <StateDot state={state} label={withNote(t(named.key, named.params), status)} />
        {renaming ? (
          <input
            autoFocus
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onBlur={() => {
              setRenaming(false);
              rename(session.key, draft);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") e.currentTarget.blur();
              else if (e.key === "Escape") {
                setDraft(session.title);
                setRenaming(false);
              }
            }}
            aria-label={t("agents.rename")}
            className="min-w-0 flex-1 rounded-sm border border-[var(--cf-accent)] bg-transparent px-1 text-ui text-[var(--cf-text)] outline-none"
          />
        ) : (
          <Tooltip label={`${status?.title ? `${session.title} — ${status.title}` : session.title} · ${t("agents.rename")}`}>
            <button
              type="button"
              onDoubleClick={() => {
                setDraft(session.title);
                setRenaming(true);
              }}
              className="min-w-0 flex-1 truncate text-left text-ui font-medium text-[var(--cf-text)]"
            >
              {session.title}
              {status?.title && <span className="ml-2 font-normal text-[var(--cf-text-muted)]">{status.title}</span>}
            </button>
          </Tooltip>
        )}
        {session.worktree && (
          <Tooltip label={session.worktree.path}>
            <span className="flex max-w-40 shrink-0 items-center gap-1 truncate rounded px-1.5 text-badge text-[var(--cf-group-code)]">
              <GitBranch size={11} aria-hidden />
              <span className="truncate">{session.worktree.branch}</span>
            </span>
          </Tooltip>
        )}
        {session.worktree && <WorktreeFollowBadge session={session} />}
        {pendingRestart && (
          <Tooltip label={t("agents.restartPendingHint")}>
            <button
              type="button"
              onClick={() => void run(() => restartNow(session.key))}
              className="flex shrink-0 items-center gap-1 rounded px-1.5 text-badge text-[var(--cf-warning)] hover:bg-overlay-hover"
            >
              <RotateCw size={11} aria-hidden />
              {t("agents.restartPending", { version: pendingRestart.version })}
            </button>
          </Tooltip>
        )}
        {takesAgent && session.agentName && (
          <Tooltip label={t("agents.worksAs", { agent: session.agentName })}>
            <span className="max-w-32 shrink-0 truncate rounded px-1.5 text-badge text-[var(--cf-text-muted)]">{session.agentName}</span>
          </Tooltip>
        )}
        {takesAgent && <IconButton label="agents.changeAgent" icon={UserCog} onClick={() => setChoosingAgent(true)} />}
        {session.worktree && (
          <IconButton label="agents.reviewWorktree" icon={GitMerge} onClick={() => onReviewWorktree(session.key)} />
        )}
        <IconButton label={synced ? "agents.syncOff" : "agents.syncOn"} icon={Link2} active={synced} onClick={() => toggleSync(session.key)} />
        <IconButton
          label={maximized ? "agents.restore" : "agents.maximize"}
          icon={maximized ? Minimize2 : Maximize2}
          onClick={() => toggleMaximized(session.key)}
        />
        {session.sessionId ? (
          <IconButton label="agents.stop" icon={StopSquare} onClick={() => void run(() => stop(session.key))} />
        ) : (
          <IconButton label="agents.start" icon={Play} onClick={() => void run(() => start(session.key))} />
        )}
        <IconButton label="agents.close" icon={X} onClick={() => void close()} />
      </header>
      <div className="relative min-h-0 flex-1">
        {session.sessionId ? (
          <Suspense fallback={null}>
            <AgentTerminal agentKey={session.key} sessionId={session.sessionId} focused={focused} webgl={webgl} />
          </Suspense>
        ) : (
          <div className="flex h-full flex-col items-center justify-center gap-3 p-4 text-center">
            <p className="text-ui text-[var(--cf-text-muted)]">
              {t("agents.stoppedHint", { cwd: session.cwd })}
            </p>
            <Button
              variant="primary"
              icon={Play}
              pending={starting}
              onClick={() => {
                setStarting(true);
                void run(() => start(session.key)).finally(() => setStarting(false));
              }}
            >
              {t("agents.start")}
            </Button>
          </div>
        )}
      </div>
      {session.sessionId && <AgentPrompt session={session} status={status} />}
      {choosingAgent && <ConsoleAgentDialog session={session} onClose={() => setChoosingAgent(false)} />}
    </section>
  );
}
