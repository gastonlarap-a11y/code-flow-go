import { useState } from "react";
import { Check, ShieldCheck } from "lucide-react";
import { Button } from "../common/Button";
import { getWorkspacePrompt, setWorkspacePrompt } from "../../lib/ipc/commands";
import { AGENT_ALLOWED_KIND, ruleFor, withAllowed } from "../../lib/agents/allowed";
import { useT } from "../../state/languageStore";
import type { AgentTaskRefusal } from "../../types/domain";

const FIELD =
  "min-w-0 flex-1 rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1 font-mono text-badge text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

/**
 * What a finished turn asked to do and was refused (TASK-040), each with the way to allow it from
 * now on: the rule that would, shown and changeable before it joins the workspace's list. Nothing
 * here runs anything — the rule holds from the next turn.
 */
export function RefusedList({ refused, workspaceId }: { refused: AgentTaskRefusal[]; workspaceId: string }) {
  const t = useT();
  if (refused.length === 0) return null;
  return (
    <section className="mt-1 rounded-md border border-[var(--cf-border)] p-2" aria-label={t("tasks.detail.refused.title")}>
      <h3 className="text-badge font-semibold text-[var(--cf-warning)]">{t("tasks.detail.refused.title")}</h3>
      <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.detail.refused.hint")}</p>
      <ul className="mt-1 flex flex-col gap-1.5">
        {refused.map((refusal) => (
          <Refusal key={`${refusal.tool}\n${refusal.what}`} refusal={refusal} workspaceId={workspaceId} />
        ))}
      </ul>
    </section>
  );
}

/** Where one refusal stands: read, its rule being written, or allowed. */
type Step = { at: "read" } | { at: "writing"; line: string; error: string } | { at: "allowed"; line: string };

function Refusal({ refusal, workspaceId }: { refusal: AgentTaskRefusal; workspaceId: string }) {
  const t = useT();
  const offered = ruleFor(refusal);
  const [step, setStep] = useState<Step>({ at: "read" });
  const [saving, setSaving] = useState(false);

  const save = async (line: string) => {
    setSaving(true);
    try {
      const stored = await getWorkspacePrompt(workspaceId, AGENT_ALLOWED_KIND);
      const next = withAllowed(stored, line);
      if (next === null) {
        setStep({ at: "writing", line, error: t("tasks.detail.refused.notARule") });
        return;
      }
      if (next !== stored) await setWorkspacePrompt(workspaceId, AGENT_ALLOWED_KIND, next);
      setStep({ at: "allowed", line: line.trim() });
    } catch (e: unknown) {
      // Said beside the rule it is about: a toast would leave the field looking saved.
      setStep({ at: "writing", line, error: String(e) });
    } finally {
      setSaving(false);
    }
  };

  return (
    <li className="flex flex-col gap-1 text-badge">
      <div className="flex flex-wrap items-start gap-x-2 gap-y-1">
        <span className="shrink-0 font-medium text-[var(--cf-text)]">{refusal.tool}</span>
        <code className="min-w-0 flex-1 font-mono break-all text-[var(--cf-text-muted)] select-text">{refusal.what}</code>
        {step.at === "read" && offered !== "" && workspaceId !== "" && (
          <Button size="sm" icon={ShieldCheck} onClick={() => setStep({ at: "writing", line: offered, error: "" })}>
            {t("tasks.detail.refused.allow")}
          </Button>
        )}
        {step.at === "read" && offered === "" && <span className="shrink-0 text-[var(--cf-text-muted)]">{t("tasks.detail.refused.notAllowable")}</span>}
      </div>
      {step.at === "writing" && (
        <form
          className="flex flex-col gap-1"
          onSubmit={(event) => {
            event.preventDefault();
            void save(step.line); // settles into its own state, error included
          }}
        >
          <div className="flex flex-wrap items-center gap-2">
            {/* The label holds the field alone: the buttons beside it have names of their own. */}
            <label className="flex min-w-0 flex-1 items-center gap-2">
              <span className="shrink-0 text-[var(--cf-text-muted)]">{t("tasks.detail.refused.rule")}</span>
              <input
                className={FIELD}
                value={step.line}
                autoFocus
                spellCheck={false}
                aria-invalid={step.error !== ""}
                onChange={(event) => setStep({ at: "writing", line: event.target.value, error: "" })}
              />
            </label>
            <Button size="sm" variant="primary" type="submit" pending={saving} disabled={step.line.trim() === ""}>
              {t("tasks.detail.refused.save")}
            </Button>
            <Button size="sm" type="button" disabled={saving} onClick={() => setStep({ at: "read" })}>
              {t("common.cancel")}
            </Button>
          </div>
          <p className="text-[var(--cf-text-muted)]">{t("tasks.detail.refused.ruleHint")}</p>
          {step.error !== "" && (
            <p role="alert" className="break-words text-[var(--cf-danger)]">
              {step.error}
            </p>
          )}
        </form>
      )}
      {step.at === "allowed" && (
        <p role="status" className="flex items-center gap-1 text-[var(--cf-success)]">
          <Check size={12} aria-hidden />
          {t("tasks.detail.refused.allowed", { rule: step.line })}
        </p>
      )}
    </li>
  );
}
