import { isAlwaysRefused, standingOf, type RefusalStanding } from "../../lib/agents/allowed";
import { useT } from "../../state/languageStore";
import type { TranslationKey } from "../../lib/i18n/translations";
import type { AgentTaskRefusal } from "../../types/domain";

const STANDING: Record<RefusalStanding, { label: TranslationKey; color: string }> = {
  open: { label: "tasks.refused.open", color: "var(--cf-warning)" },
  allowed: { label: "tasks.refused.alreadyAllowed", color: "var(--cf-success)" },
  kept: { label: "tasks.refused.kept", color: "var(--cf-text-muted)" },
  fixed: { label: "tasks.refused.fixed", color: "var(--cf-text-muted)" },
};

/**
 * What one finished turn asked to do and was refused (TASK-040), as a record of that turn: each
 * line says where it stands now against the workspace's lists, and nothing is decided here — the
 * task's one list is where the person allows it (TASK-044). A turn's list that offered its own
 * button asked again for what another turn's list had already been answered.
 */
export function RefusedList({
  refused,
  rules,
  patterns,
}: {
  refused: readonly AgentTaskRefusal[];
  rules: readonly string[];
  patterns: readonly string[];
}) {
  const t = useT();
  if (refused.length === 0) return null;
  return (
    <section className="mt-1 rounded-md border border-[var(--cf-border)] p-2" aria-label={t("tasks.detail.refused.title")}>
      <h3 className="text-badge font-semibold text-[var(--cf-text)]">{t("tasks.detail.refused.title")}</h3>
      <ul className="mt-1 flex flex-col gap-1">
        {refused.map((refusal) => {
          // A commit or a push is refused to every turn: said as that, not as something to allow.
          const always = isAlwaysRefused(refusal);
          const standing = STANDING[always ? "kept" : standingOf(refusal, rules, patterns)];
          return (
            <li key={`${refusal.tool}\n${refusal.what}`} className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 text-badge">
              <span className="shrink-0 font-medium text-[var(--cf-text)]">{refusal.tool}</span>
              <code className="min-w-0 flex-1 font-mono break-all text-[var(--cf-text-muted)] select-text">{refusal.what}</code>
              <span className="shrink-0" style={{ color: standing.color }}>
                {t(always ? "tasks.refused.always" : standing.label)}
                {refusal.outside ? ` · ${t("tasks.refused.outsideShort")}` : ""}
              </span>
            </li>
          );
        })}
      </ul>
    </section>
  );
}
