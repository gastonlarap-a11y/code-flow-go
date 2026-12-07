import { useState } from "react";
import { ArrowRight, RotateCcw, ShieldCheck } from "lucide-react";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { linesOf, type RefusalRow } from "../../lib/agents/refusals";
import { useT } from "../../state/languageStore";
import type { TranslationKey } from "../../lib/i18n/translations";
import type { RefusalStanding } from "../../lib/agents/allowed";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1 font-mono text-badge text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

const NOTE_FIELD =
  "w-full resize-y rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

/** Why a line that cannot be ticked cannot be. */
const CLOSED_LABEL: Record<Exclude<RefusalStanding, "open">, TranslationKey> = {
  kept: "tasks.refused.kept",
  allowed: "tasks.refused.alreadyAllowed",
  fixed: "tasks.refused.fixed",
};

/**
 * Everything a task was refused, in one list (TASK-044): each thing once, ticked or not, with the
 * rules that would allow it shown and changeable before they join the workspace's list.
 *
 * With `waits`, a run is stopped for this decision: the person allows what they tick and has the
 * step repeated, or goes on without any of it. Without it nothing waits — allowing holds from the
 * next turn, of this task or another.
 */
export function RefusedPanel({
  rows,
  waits,
  busy,
  onAllow,
}: {
  rows: readonly RefusalRow[];
  /** The run stopped for this decision, and the two ways on from it. */
  waits?: {
    /** The step that was refused, for the buttons to name. */
    step: string;
    /** Has the step repeated, with what was allowed and what the person added. */
    onRepeat: (allowed: readonly string[], note: string) => Promise<void>;
    onGoOn: () => Promise<void>;
  };
  /** A decision already under way, here or in the dialog's other answers. */
  busy: boolean;
  /** Adds the lines to the workspace's list; false when one of them is not a rule. */
  onAllow: (lines: readonly string[]) => Promise<boolean>;
}) {
  const t = useT();
  const halted = waits !== undefined;
  // What the person changed: a line they unticked or ticked, a rule they rewrote. Everything else
  // is as the list offers it — the latest turn's lines ticked, earlier ones not.
  const [ticked, setTicked] = useState<Record<string, boolean>>({});
  const [written, setWritten] = useState<Record<string, string>>({});
  const [note, setNote] = useState("");
  const [doing, setDoing] = useState<"allow" | "repeat" | "go-on" | null>(null);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(0);

  const open = rows.filter((row) => row.standing === "open");
  const isTicked = (row: RefusalRow) => ticked[row.key] ?? row.latest;
  const fieldOf = (row: RefusalRow) => written[row.key] ?? row.lines.join("\n");
  const chosen = open.filter(isTicked);
  const lines = linesOf(chosen.map(fieldOf));

  const run = async (kind: "allow" | "repeat" | "go-on", action: () => Promise<void>) => {
    setDoing(kind);
    setError("");
    try {
      await action();
    } catch (e: unknown) {
      // Said beside the list it is about: a toast would leave the rules looking saved.
      setError(String(e));
    } finally {
      setDoing(null);
    }
  };
  /** Saves what is ticked; false when there was something to save and it could not be. */
  const allow = async (): Promise<boolean> => {
    if (lines.length === 0) return true;
    if (!(await onAllow(lines))) {
      setError(t("tasks.detail.refused.notARule"));
      return false;
    }
    setSaved(lines.length);
    return true;
  };
  const locked = busy || doing !== null;

  return (
    <section className="flex flex-col gap-2" aria-label={t("tasks.refused.title")}>
      <p className="text-badge text-[var(--cf-text-muted)]">{t(halted ? "tasks.refused.hintHalted" : "tasks.refused.hint")}</p>
      <ul className="flex flex-col gap-2">
        {rows.map((row) => (
          <li key={row.key} className="flex items-start gap-2 text-badge">
            {row.standing === "open" ? (
              <Checkbox
                className="mt-0.5"
                checked={isTicked(row)}
                disabled={locked}
                onChange={(on) => {
                  setTicked((held) => ({ ...held, [row.key]: on }));
                  setSaved(0);
                }}
              />
            ) : (
              <span aria-hidden className="mt-0.5 h-4 w-4 shrink-0" />
            )}
            <div className="flex min-w-0 flex-1 flex-col gap-1">
              <p className="flex flex-wrap items-baseline gap-x-2">
                <span className="shrink-0 font-medium text-[var(--cf-text)]">{row.refusal.tool}</span>
                <code className="min-w-0 flex-1 font-mono break-all text-[var(--cf-text-muted)] select-text">{row.refusal.what}</code>
              </p>
              {row.refusal.outside && <p className="text-[var(--cf-warning)]">{t("tasks.refused.outside")}</p>}
              {row.standing === "open" ? (
                <label className="flex flex-col gap-0.5">
                  <span className="text-[var(--cf-text-muted)]">{t("tasks.refused.rules")}</span>
                  <textarea
                    className={FIELD}
                    rows={Math.max(1, fieldOf(row).split("\n").length)}
                    value={fieldOf(row)}
                    spellCheck={false}
                    disabled={locked || !isTicked(row)}
                    onChange={(event) => {
                      setWritten((held) => ({ ...held, [row.key]: event.target.value }));
                      setSaved(0);
                    }}
                  />
                </label>
              ) : (
                <p className={row.standing === "allowed" ? "text-[var(--cf-success)]" : "text-[var(--cf-text-muted)]"}>{t(CLOSED_LABEL[row.standing])}</p>
              )}
            </div>
          </li>
        ))}
      </ul>
      {open.length > 0 && <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.detail.refused.ruleHint")}</p>}

      {halted && (
        <textarea
          value={note}
          onChange={(event) => setNote(event.target.value)}
          rows={2}
          disabled={locked}
          aria-label={t("tasks.refused.note")}
          placeholder={t("tasks.refused.notePlaceholder")}
          className={NOTE_FIELD}
        />
      )}
      {error !== "" && (
        <p role="alert" className="text-badge break-words text-[var(--cf-danger)]">
          {error}
        </p>
      )}
      <div className="flex flex-wrap items-center justify-end gap-2">
        <span role="status" className="min-w-0 flex-1 text-badge text-[var(--cf-success)]">
          {saved > 0 && !halted ? t("tasks.refused.saved", { n: saved }) : ""}
        </span>
        {waits ? (
          <>
            <Button size="sm" icon={ArrowRight} pending={doing === "go-on"} disabled={locked} onClick={() => void run("go-on", waits.onGoOn)}>
              {t("tasks.refused.goOn")}
            </Button>
            <Button
              size="sm"
              variant="primary"
              icon={lines.length > 0 ? ShieldCheck : RotateCcw}
              pending={doing === "repeat"}
              disabled={locked}
              onClick={() =>
                void run("repeat", async () => {
                  if (await allow()) await waits.onRepeat(lines, note.trim());
                })
              }
            >
              {lines.length > 0 ? t("tasks.refused.allowAndRepeat", { n: chosen.length, step: waits.step }) : t("tasks.refused.repeat", { step: waits.step })}
            </Button>
          </>
        ) : (
          <Button
            size="sm"
            variant="primary"
            icon={ShieldCheck}
            pending={doing === "allow"}
            disabled={locked || lines.length === 0}
            onClick={() =>
              void run("allow", async () => {
                await allow();
              })
            }
          >
            {t("tasks.refused.allow", { n: chosen.length })}
          </Button>
        )}
      </div>
    </section>
  );
}
