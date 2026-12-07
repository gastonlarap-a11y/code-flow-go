import { useEffect, useRef, useState } from "react";
import { ChevronDown, Plus, Trash2 } from "lucide-react";
import { Button } from "../common/Button";
import { IconButton } from "../common/IconButton";
import { deleteWorkspaceMcp, listWorkspaceMcps, upsertWorkspaceMcp } from "../../lib/ipc/commands";
import { useWorkspaceStore } from "../../state/workspaceStore";
import type { WorkspaceMcp } from "../../types/domain";
import { confirmAction } from "../../state/confirmStore";
import { useT } from "../../state/languageStore";
import { Checkbox } from "../common/Checkbox";
import { useTaskProvider } from "../../state/aiProviderStore";
import { isAgenticProvider } from "../../lib/aiProviders";

/** How long typing must pause before a row is saved. */
const MCP_SAVE_DELAY_MS = 500;

/**
 * The names a background turn can be handed (TASK-037): the name goes into the engine's allow
 * list. Mirrors `turnServerName` in `backend/app/agenttasks.go`.
 */
const TURN_SERVER_NAME = /^[A-Za-z0-9_-]+$/;

export function McpSettings() {
  const t = useT();
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  // MCP servers are handed to the review/analyze/chat flows; the chat task is the representative
  // one for "will MCP be used at all".
  const agentic = isAgenticProvider(useTaskProvider("chat"));
  const [mcps, setMcps] = useState<WorkspaceMcp[]>([]);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const pending = useRef(new Map<string, WorkspaceMcp>());
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());

  const reload = async (id: string) => {
    setMcps(await listWorkspaceMcps(id));
  };

  // Saves one row's latest edit, and says on the row when the backend refused it.
  const flush = async (id: string) => {
    timers.current.delete(id);
    const row = pending.current.get(id);
    if (!row) return;
    pending.current.delete(id);
    try {
      await upsertWorkspaceMcp(row.id, row.workspace_id, row.name, row.command, row.args, row.env, row.enabled);
      setErrors(({ [id]: _cleared, ...rest }) => rest);
    } catch (err) {
      setErrors((prev) => ({ ...prev, [id]: err instanceof Error ? err.message : String(err) }));
    }
  };

  // Leaving Settings mid-typing still saves what was typed.
  useEffect(() => {
    const scheduled = timers.current;
    const unsaved = pending.current;
    return () => {
      for (const timer of scheduled.values()) clearTimeout(timer);
      scheduled.clear();
      for (const row of unsaved.values()) {
        void upsertWorkspaceMcp(row.id, row.workspace_id, row.name, row.command, row.args, row.env, row.enabled)
          // Unmounted: nowhere left to show it, and the next visit shows the stored row.
          .catch(() => undefined);
      }
      unsaved.clear();
    };
  }, []);

  useEffect(() => {
    if (workspaceId) void reload(workspaceId);
    else setMcps([]);
  }, [workspaceId]);

  if (!workspaceId) {
    return (
      <section>
        <h3 className="mb-1 text-title font-semibold">{t("settings.mcpsTitle")}</h3>
        <p className="text-relaxed text-[var(--cf-text-muted)]">{t("settings.mcpsSelectWorkspace")}</p>
      </section>
    );
  }

  const addMcp = async () => {
    const created = await upsertWorkspaceMcp(undefined, workspaceId, t("settings.newMcpName"), "", "", "", true);
    await reload(workspaceId);
    setExpandedId(created.id);
  };

  // Typing used to save on every keystroke — a write per character, and an error (a reserved
  // name, say) thrown into nothing. Now the screen updates at once and the row is saved once the
  // typing pauses; a checkbox saves straight away.
  const update = (mcp: WorkspaceMcp, patch: Partial<WorkspaceMcp>, immediate = false) => {
    const next = { ...mcp, ...patch };
    setMcps((prev) => prev.map((m) => (m.id === mcp.id ? next : m)));
    pending.current.set(next.id, next);
    const existing = timers.current.get(next.id);
    if (existing) clearTimeout(existing);
    if (immediate) {
      void flush(next.id);
      return;
    }
    timers.current.set(
      next.id,
      setTimeout(() => void flush(next.id), MCP_SAVE_DELAY_MS),
    );
  };

  const remove = async (mcp: WorkspaceMcp) => {
    if (!(await confirmAction(t("settings.removeMcpConfirm", { name: mcp.name })))) return;
    await deleteWorkspaceMcp(mcp.id);
    await reload(workspaceId);
  };

  return (
    <section>
      <div className="mb-1 flex items-center justify-between">
        <h3 className="text-title font-semibold">{t("settings.mcpsTitle")}</h3>
        <Button variant="ghost" size="sm" icon={Plus} onClick={addMcp}>
          {t("settings.addMcp")}
        </Button>
      </div>
      <p className="mb-1.5 text-relaxed text-[var(--cf-text-muted)]">{t("settings.mcpsHint")}</p>
      {/* What switching one on means for a turn nobody watches (TASK-037): said here, where it is decided. */}
      <p className="mb-3 text-relaxed text-[var(--cf-text-muted)]">{t("settings.mcpsUnattended")}</p>

      {!agentic && (
        <p className="mb-3 rounded-md border border-[var(--cf-border)] bg-[color-mix(in_oklab,var(--cf-warning)_10%,transparent)] px-2.5 py-1.5 text-body text-[var(--cf-text-muted)]">
          {t("settings.mcpsNotAgentic")}
        </p>
      )}

      <div className="space-y-2">
        {mcps.map((mcp) => {
          const isOpen = expandedId === mcp.id;
          return (
            <div key={mcp.id} className="rounded-lg border border-[var(--cf-border)]">
              <div className="flex items-center gap-2 p-2.5">
                <button
                  type="button"
                  onClick={() => setExpandedId(isOpen ? null : mcp.id)}
                  className="flex min-w-0 flex-1 items-center gap-2 text-left"
                >
                  <ChevronDown
                    size={14}
                    className={`shrink-0 text-[var(--cf-text-muted)] transition-transform ${isOpen ? "" : "-rotate-90"}`}
                  />
                  <span className={`truncate text-body font-medium ${mcp.enabled ? "" : "text-[var(--cf-text-muted)]"}`}>
                    {mcp.name || t("settings.newMcpName")}
                  </span>
                  {mcp.command && !isOpen && (
                    <span className="truncate font-mono text-badge text-[var(--cf-text-muted)]">{mcp.command}</span>
                  )}
                  {!mcp.enabled && (
                    <span className="shrink-0 rounded-full bg-black/[0.05] px-1.5 py-0.5 text-badge text-[var(--cf-text-muted)] dark:bg-white/[0.08]">
                      {t("settings.disabled")}
                    </span>
                  )}
                </button>
                <label className="flex shrink-0 items-center gap-1.5 text-body text-[var(--cf-text-muted)]">
                  <Checkbox checked={mcp.enabled} onChange={(checked) => update(mcp, { enabled: checked }, true)} />
                  {t("settings.enabled")}
                </label>
                {/* One row among many: a labelled 24px icon rather than a wide button, but the
                    label is required either way. It had none at all. */}
                <IconButton
                  label="settings.removeMcp"
                  icon={Trash2}
                  variant="danger"
                  className="shrink-0"
                  onClick={() => remove(mcp)}
                />
              </div>

              {isOpen && (
                <div className="border-t border-[var(--cf-border)] p-3">
                  <input
                    value={mcp.name}
                    aria-label={t("settings.newMcpName")}
                    onChange={(e) => update(mcp, { name: e.target.value })}
                    placeholder={t("settings.newMcpName")}
                    className="mb-1.5 w-full rounded-md border border-[var(--cf-border)] bg-transparent px-2 py-1 text-body font-medium outline-none focus:border-[var(--cf-accent)]"
                  />
                  {mcp.enabled && !TURN_SERVER_NAME.test(mcp.name) && (
                    <p className="mb-1.5 text-body text-[var(--cf-text-muted)]">{t("settings.mcpNameUnattended")}</p>
                  )}
                  <div className="mb-1.5 flex gap-1.5">
                    <input
                      value={mcp.command}
                      aria-label={t("settings.mcpCommand")}
                      onChange={(e) => update(mcp, { command: e.target.value })}
                      placeholder={t("settings.mcpCommandPlaceholder")}
                      className="flex-1 rounded-md border border-[var(--cf-border)] bg-transparent px-2 py-1 font-mono text-body outline-none focus:border-[var(--cf-accent)]"
                    />
                    <input
                      value={mcp.args}
                      aria-label={t("settings.mcpArgs")}
                      onChange={(e) => update(mcp, { args: e.target.value })}
                      placeholder={t("settings.mcpArgsPlaceholder")}
                      className="flex-1 rounded-md border border-[var(--cf-border)] bg-transparent px-2 py-1 font-mono text-body outline-none focus:border-[var(--cf-accent)]"
                    />
                  </div>
                  <textarea
                    value={mcp.env}
                    aria-label={t("settings.mcpEnv")}
                    onChange={(e) => update(mcp, { env: e.target.value })}
                    rows={2}
                    placeholder={t("settings.mcpEnvPlaceholder")}
                    className="w-full resize-none rounded-md border border-[var(--cf-border)] bg-transparent px-2 py-1 font-mono text-body outline-none focus:border-[var(--cf-accent)]"
                  />
                </div>
              )}
              {errors[mcp.id] && (
                <p role="alert" className="border-t border-[var(--cf-border)] px-3 py-1.5 text-body text-[var(--cf-danger)]">
                  {errors[mcp.id]}
                </p>
              )}
            </div>
          );
        })}
        {mcps.length === 0 && <p className="text-body text-[var(--cf-text-muted)]">{t("settings.noMcps")}</p>}
      </div>
    </section>
  );
}
