import { useEffect, useMemo, useState } from "react";
import {
  BellRing,
  Columns2,
  Grid2x2,
  LayoutGrid,
  LayoutPanelLeft,
  ListTodo,
  Play,
  Plus,
  RectangleHorizontal,
  RotateCw,
  SlidersHorizontal,
  SquareTerminal,
} from "lucide-react";
import { pushErrorToast } from "../../state/toastStore";
import { useAgentTasksStore } from "../../state/agentTasksStore";
import { Tabs } from "../common/Tabs";
import { TaskBoard } from "./TaskBoard";
import { useAgentsStore, needsUser, type AgentSession } from "../../state/agentsStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { inWorkspace } from "../../lib/agents/workspaceScope";
import { useT } from "../../state/languageStore";
import { gridShape, usesWebgl, visibleKeys, type AgentLayout } from "../../lib/agents/layout";
import { displayState, sinceLabel, stateLabel, STATE_RANK, withNote } from "../../lib/agents/status";
import type { TranslationKey } from "../../lib/i18n/translations";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { IconButton } from "../common/IconButton";
import { EmptyState } from "../common/EmptyState";
import { AgentPane } from "./AgentPane";
import { NewAgentDialog } from "./NewAgentDialog";
import { PresetsDialog } from "./PresetsDialog";
import { StateDot } from "./StateDot";
import { WorktreeDialog } from "./WorktreeDialog";
import type { LucideIcon } from "lucide-react";
import { CARD } from "../common/panelChrome";

const LAYOUTS: { id: AgentLayout; icon: LucideIcon; label: TranslationKey }[] = [
  { id: "auto", icon: LayoutGrid, label: "agents.layout.auto" },
  // Not `Square`: the filled one is stop, the outlined one Windows' maximize (UX-REDESIGN II.3).
  { id: "single", icon: RectangleHorizontal, label: "agents.layout.single" },
  { id: "columns", icon: Columns2, label: "agents.layout.columns" },
  { id: "grid", icon: Grid2x2, label: "agents.layout.grid" },
];

/**
 * The agents view (22-agent-terminals.md): every console of the workspace in view at once (AGT-047),
 * the ones that want the user first.
 *
 * The list on the left is that whole set, sorted by what needs the user; the grid shows the consoles
 * the layout fits, each mounted only while it is on screen (AGT-002).
 */
export function AgentsView() {
  const t = useT();
  const allSessions = useAgentsStore((s) => s.sessions);
  // The consoles of the workspace in view (AGT-047); another's keep running and still notify.
  const activeWorkspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const sessions = useMemo(() => allSessions.filter((s) => inWorkspace(s, activeWorkspaceId)), [allSessions, activeWorkspaceId]);
  const statuses = useAgentsStore((s) => s.statuses);
  const layout = useAgentsStore((s) => s.layout);
  const focusedKey = useAgentsStore((s) => s.focusedKey);
  const maximizedKey = useAgentsStore((s) => s.maximizedKey);
  const opening = useAgentsStore((s) => s.opening);
  const outdated = useAgentsStore((s) => Object.keys(s.pendingRestarts).length);
  const projects = useWorkspaceStore((s) => s.projectsByWorkspace);
  const { setLayout, focus, startAll, restartPending } = useAgentsStore.getState();

  const [dialog, setDialog] = useState<
    // `closing`: opened by closing the console, whose worktree holds work to decide on first (AGT-038).
    { kind: "none" } | { kind: "new" } | { kind: "presets" } | { kind: "worktree"; key: string; closing?: boolean }
  >({ kind: "none" });
  // Consoles or the task board (23-agent-tasks.md); a console's pane is rebuilt from its snapshot
  // when it comes back on screen (AGT-002), so switching away costs it nothing.
  const mode = useAgentsStore((s) => s.mode);
  const { setMode } = useAgentsStore.getState();
  const activeTasks = useAgentTasksStore((s) => s.tasks.filter((task) => task.status === "active" || task.status === "review").length);
  const [onlyAttention, setOnlyAttention] = useState(false);
  const [now, setNow] = useState(() => Date.now());

  // The "last output" column ticks while the view is open; nothing runs while it is not.
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 5000);
    return () => clearInterval(timer);
  }, []);

  const projectName = useMemo(() => {
    const names = new Map<string, string>();
    for (const list of Object.values(projects)) for (const p of list) names.set(p.id, p.name);
    return (id: string | null) => (id ? (names.get(id) ?? "—") : "—");
  }, [projects]);

  const stateOf = (session: AgentSession) =>
    displayState(session.sessionId, session.sessionId ? statuses[session.sessionId] : undefined);

  const listed = useMemo(() => {
    const rows = sessions.filter((s) => !onlyAttention || (s.sessionId && needsUser(statuses[s.sessionId])));
    return rows.sort((a, b) => STATE_RANK[stateOf(a)] - STATE_RANK[stateOf(b)]); // `rows` is a fresh array
    // stateOf reads `statuses`, which is a dependency.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sessions, statuses, onlyAttention]);

  const order = sessions.map((s) => s.key);
  const shown = visibleKeys(order, layout, focusedKey, maximizedKey);
  const shape = gridShape(maximizedKey ? "single" : layout, shown.length);
  const stopped = sessions.filter((s) => !s.sessionId).length;
  // Every workspace's: "Next waiting" goes to one in another workspace too, and focus switches there.
  const waiting = allSessions.filter((s) => s.sessionId && needsUser(statuses[s.sessionId]));
  const reviewing = dialog.kind === "worktree" ? allSessions.find((s) => s.key === dialog.key) : undefined;

  const goToNextWaiting = () => {
    const next = waiting.find((s) => s.key !== focusedKey) ?? waiting[0];
    if (!next) return;
    if (!shown.includes(next.key)) useAgentsStore.setState({ maximizedKey: null });
    focus(next.key);
  };

  return (
    <div className={`flex h-full min-h-0 flex-col overflow-hidden ${CARD}`}>
      <div role="toolbar" aria-label={t("agents.title")} className="flex h-9 shrink-0 items-center gap-1.5 border-b border-[var(--cf-border)] px-3">
        <LayoutPanelLeft size={15} className="text-[var(--cf-group-tools)]" aria-hidden />
        <h1 className="mr-2 text-ui font-semibold">{t("agents.title")}</h1>
        <Tabs
          options={[
            { id: "consoles", labelKey: "agents.tab.consoles", icon: SquareTerminal },
            { id: "board", labelKey: "agents.tab.board", icon: ListTodo, ...(activeTasks > 0 ? { badge: activeTasks } : {}) },
          ]}
          activeId={mode}
          onSelect={setMode}
          layoutId="agents-mode"
          label={t("agents.title")}
        />
        <div className="mx-2 h-5 w-px bg-[var(--cf-border)]" aria-hidden />
        <Button variant="primary" size="sm" icon={Plus} onClick={() => setDialog({ kind: "new" })}>
          {t("agents.new")}
        </Button>
        <IconButton label="agents.presetsTitle" icon={SlidersHorizontal} onClick={() => setDialog({ kind: "presets" })} />
        {mode === "consoles" && (
          <>
            <div className="mx-2 h-5 w-px bg-[var(--cf-border)]" aria-hidden />
            <div role="radiogroup" aria-label={t("agents.layout")} className="flex items-center gap-0.5">
              {LAYOUTS.map((l) => (
                <IconButton key={l.id} label={l.label} icon={l.icon} active={layout === l.id} role="radio" aria-checked={layout === l.id} onClick={() => setLayout(l.id)} />
              ))}
            </div>
          </>
        )}
        <div className="flex-1" />
        {waiting.length > 0 && (
          <Button size="sm" icon={BellRing} onClick={goToNextWaiting}>
            {t("agents.nextWaiting", { n: waiting.length })}
          </Button>
        )}
        {outdated > 0 && (
          <Button size="sm" icon={RotateCw} onClick={() => void restartPending().catch((error: unknown) => pushErrorToast(String(error)))}>
            {t("agents.restartAllPending", { n: outdated })}
          </Button>
        )}
        {stopped > 0 && (
          <Button size="sm" icon={Play} onClick={() => void startAll()}>
            {t("agents.startAll", { n: stopped })}
          </Button>
        )}
      </div>

      {mode === "board" ? (
        <TaskBoard
          onReviewWork={(key) => setDialog({ kind: "worktree", key })}
          onOpenConsole={(key) => {
            if (!shown.includes(key)) useAgentsStore.setState({ maximizedKey: null });
            focus(key);
            setMode("consoles");
          }}
        />
      ) : sessions.length === 0 ? (
        <div className="flex min-h-0 flex-1 items-center justify-center">
          <EmptyState
            icon={LayoutPanelLeft}
            title={t("agents.empty")}
            action={
              <Button variant="primary" size="sm" icon={Plus} onClick={() => setDialog({ kind: "new" })}>
                {t("agents.new")}
              </Button>
            }
          />
        </div>
      ) : (
        <div className="flex min-h-0 flex-1">
          <nav aria-label={t("agents.list")} className="flex w-60 shrink-0 flex-col border-r border-[var(--cf-border)]">
            <label className="flex items-center gap-2 border-b border-[var(--cf-border)] px-3 py-2 text-badge text-[var(--cf-text-muted)]">
              <Checkbox checked={onlyAttention} onChange={setOnlyAttention} />
              {t("agents.onlyWaiting")}
            </label>
            <ul className="min-h-0 flex-1 overflow-auto py-1">
              {listed.length === 0 && (
                <li className="px-3 py-2 text-badge text-[var(--cf-text-muted)]">{t("agents.noneWaiting")}</li>
              )}
              {listed.map((session) => {
                const state = stateOf(session);
                const status = session.sessionId ? statuses[session.sessionId] : undefined;
                const active = session.key === focusedKey;
                const named = stateLabel(state, status);
                return (
                  <li key={session.key}>
                    <button
                      type="button"
                      aria-current={active || undefined}
                      onClick={() => {
                        if (!shown.includes(session.key)) useAgentsStore.setState({ maximizedKey: null });
                        focus(session.key);
                      }}
                      className={`flex w-full items-center gap-2 px-3 py-1.5 text-left ${active ? "bg-[var(--cf-accent-soft)]" : "hover:bg-overlay-hover"}`}
                    >
                      <StateDot state={state} label={withNote(t(named.key, named.params), status)} />
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-ui">{session.title}</span>
                        <span className="block truncate text-badge text-[var(--cf-text-muted)]">
                          {projectName(session.projectId)}
                          {session.worktree ? ` · ${session.worktree.branch}` : ""}
                        </span>
                        {/* What the agent said — its question, or what it finished (AGT-022). The
                            dot's tooltip carries it whole when this line cuts it short. */}
                        {status?.note && (
                          <span className="block truncate text-badge text-[var(--cf-text)]">{status.note}</span>
                        )}
                      </span>
                      <span className="shrink-0 text-badge tabular-nums text-[var(--cf-text-muted)]">
                        {status ? sinceLabel(status.last_output_at, now) : ""}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          </nav>
          <div
            className="grid min-h-0 min-w-0 flex-1 gap-2 p-2"
            style={{
              gridTemplateColumns: `repeat(${shape.cols}, minmax(0, 1fr))`,
              gridTemplateRows: `repeat(${shape.rows}, minmax(0, 1fr))`,
            }}
          >
            {shown.map((key, index) => {
              const session = sessions.find((s) => s.key === key);
              return session ? (
                <AgentPane
                  key={key}
                  session={session}
                  webgl={usesWebgl(index)}
                  onReviewWorktree={(k) => setDialog({ kind: "worktree", key: k })}
                  onCloseHoldsWork={(k) => setDialog({ kind: "worktree", key: k, closing: true })}
                />
              ) : null;
            })}
          </div>
        </div>
      )}

      {(dialog.kind === "new" || opening) && (
        <NewAgentDialog
          // Asked for from elsewhere, in a context folder (AGT-029): a fresh dialog, seeded with it.
          key={opening ? `${opening.folder}\n${opening.task}` : "new"}
          initialFolder={opening?.folder}
          initialTask={opening?.task}
          onClose={() => {
            setDialog({ kind: "none" });
            useAgentsStore.getState().clearOpening();
          }}
        />
      )}
      {dialog.kind === "presets" && <PresetsDialog onClose={() => setDialog({ kind: "none" })} />}
      {reviewing && (
        <WorktreeDialog
          session={reviewing}
          closing={dialog.kind === "worktree" && dialog.closing === true}
          onClose={() => setDialog({ kind: "none" })}
        />
      )}
    </div>
  );
}
