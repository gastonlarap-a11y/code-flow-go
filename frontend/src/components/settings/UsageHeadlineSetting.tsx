import { useEffect } from "react";
import { Select } from "../common/Select";
import { ANY_PROVIDER, parseHeadline, type HeadlineChoice } from "../../lib/usage/format";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";
import { useUsageStore } from "../../state/usageStore";

/** The agents whose limits the pill can show, by the name `usage_snapshot` gives each. */
const PROVIDERS = ["claude", "codex", "gemini"] as const;

/**
 * The `usage_headline` setting (USAGE-010): which window the status bar's usage pill shows.
 * Claude's open session unless changed — the limit spent and given back within a working day —
 * and the highest of everything for whoever wants the old warning of the nearest cut-off.
 */
export function UsageHeadlineSetting() {
  const t = useT();
  const choice = useUsageStore((s) => s.headline);

  useEffect(() => {
    void useUsageStore.getState().loadHeadline();
  }, []);

  const change = (next: HeadlineChoice) =>
    // The store goes back to the stored choice when the write fails; the toast says why.
    void useUsageStore.getState().setHeadline(next).catch((e: unknown) => pushErrorToast(String(e)));

  return (
    <div className="mb-4 flex items-start justify-between gap-4 rounded-md border border-[var(--cf-border)] px-3 py-2.5">
      <div className="min-w-0">
        <p className="text-body font-medium">{t("settings.usageHeadline")}</p>
        <p className="mt-0.5 text-relaxed text-[var(--cf-text-muted)]">{t("settings.usageHeadlineHint")}</p>
      </div>
      {/* Fixed widths: the menu is as wide as its button, and a button sized to the chosen label
          cuts the longer ones short. */}
      <div className="flex shrink-0 items-center gap-2">
        <div className="w-36">
          <Select
            size="sm"
            ariaLabel={t("settings.usageHeadlineProvider")}
            value={choice.provider}
            onChange={(provider) => change({ ...choice, provider })}
            options={[
              ...PROVIDERS.map((id) => ({ value: id, label: t(`settings.usageHeadlineProvider.${id}`) })),
              { value: ANY_PROVIDER, label: t("settings.usageHeadlineProvider.any") },
            ]}
          />
        </div>
        <div className="w-36">
          <Select
            size="sm"
            ariaLabel={t("settings.usageHeadlineWindow")}
            value={choice.window}
            onChange={(window) => change(parseHeadline(`${choice.provider}:${window}`))}
            options={[
              { value: "session", label: t("usage.session") },
              { value: "week", label: t("usage.week") },
              { value: "highest", label: t("settings.usageHeadlineWindow.highest") },
            ]}
          />
        </div>
      </div>
    </div>
  );
}
