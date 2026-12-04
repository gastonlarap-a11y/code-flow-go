import { useEffect, useState } from "react";
import { History, Undo2 } from "lucide-react";
import { Button } from "../common/Button";
import { listAgentTurns, restoreAgentTurn } from "../../lib/ipc/commands";
import { confirmAction } from "../../state/confirmStore";
import { useToastStore } from "../../state/toastStore";
import { useT } from "../../state/languageStore";
import type { AgentTurn } from "../../types/domain";

/** How many of a turn's paths are listed before the rest are only counted. */
const PATHS_SHOWN = 40;

const clock = (seconds: number) => new Date(seconds * 1000).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });

/**
 * Where each of an agent's turns began (AGT-027), and the way back: every file that differs from
 * a turn's start can be put back as it was then, alone or all at once. Nothing of git's moves —
 * what the agent committed stays committed, and going back is an edit on top of it.
 */
export function TurnsPanel({
  path,
  onRestored,
}: {
  /** The checkout the agent works in. */
  path: string;
  /** Called after files were written, so what is shown around this panel can be read again. */
  onRestored: () => void;
}) {
  const t = useT();
  const [turns, setTurns] = useState<AgentTurn[] | null>(null);
  const [openId, setOpenId] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [reads, setReads] = useState(0);

  useEffect(() => {
    let alive = true;
    void listAgentTurns(path)
      // A list that cannot be read costs this panel, not the dialog it sits in.
      .catch(() => [] as AgentTurn[])
      .then((found) => {
        if (alive) setTurns(found);
      });
    return () => {
      alive = false;
    };
  }, [path, reads]);

  // A turn that began with the checkout as it is now has nothing to go back to.
  const reachable = (turns ?? []).filter((turn) => turn.changed_paths.length > 0);
  if (reachable.length === 0) return null;

  const restore = async (turn: AgentTurn, paths: string[]) => {
    const n = paths.length === 0 ? turn.changed_paths.length : paths.length;
    if (!(await confirmAction(t("agents.turns.confirm", { n, time: clock(turn.created_at) }), true, t("agents.turns.restore")))) return;
    setBusy(true);
    try {
      const written = await restoreAgentTurn(path, turn.id, paths);
      useToastStore.getState().pushToast(t("agents.turns.restored", { n: written.length }), "success");
      setReads((r) => r + 1);
      onRestored();
    } catch (e) {
      useToastStore.getState().pushToast(String(e), "error");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3">
      <h3 className="flex items-center gap-2 font-semibold">
        <History size={15} aria-hidden />
        {t("agents.turns.title")}
      </h3>
      <p className="text-badge text-[var(--cf-text-muted)]">{t("agents.turns.hint")}</p>
      <ul className="flex max-h-64 flex-col gap-1 overflow-auto">
        {reachable.map((turn) => {
          const open = openId === turn.id;
          return (
            <li key={turn.id} className="flex flex-col rounded-md border border-[var(--cf-border)]">
              <div className="flex items-center gap-2 px-2 py-1">
                <button
                  type="button"
                  aria-expanded={open}
                  onClick={() => setOpenId(open ? null : turn.id)}
                  className="cf-focusable flex min-w-0 flex-1 items-center gap-2 rounded py-0.5 text-left hover:bg-overlay-hover"
                >
                  <span className="tabular-nums">{clock(turn.created_at)}</span>
                  <span className="text-badge text-[var(--cf-text-muted)]">{t("agents.turns.files", { n: turn.changed_paths.length })}</span>
                </button>
                <Button size="sm" icon={Undo2} disabled={busy} onClick={() => void restore(turn, [])}>
                  {t("agents.turns.restoreAll")}
                </Button>
              </div>
              {open && (
                <ul className="flex flex-col border-t border-[var(--cf-border)] px-2 py-1">
                  {turn.changed_paths.slice(0, PATHS_SHOWN).map((file) => (
                    <li key={file} className="flex items-center gap-2">
                      <span className="min-w-0 flex-1 truncate font-mono text-badge">{file}</span>
                      <Button size="sm" variant="ghost" disabled={busy} onClick={() => void restore(turn, [file])}>
                        {t("agents.turns.restore")}
                      </Button>
                    </li>
                  ))}
                  {turn.changed_paths.length > PATHS_SHOWN && (
                    <li className="text-badge text-[var(--cf-text-muted)]">
                      {t("agents.turns.more", { n: turn.changed_paths.length - PATHS_SHOWN })}
                    </li>
                  )}
                </ul>
              )}
            </li>
          );
        })}
      </ul>
    </section>
  );
}
