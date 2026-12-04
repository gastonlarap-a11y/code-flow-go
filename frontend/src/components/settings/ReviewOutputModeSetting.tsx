import { useEffect, useState } from "react";
import { Select } from "../common/Select";
import { getSetting, setSetting } from "../../lib/ipc/commands";
import { parseReviewOutputMode, REVIEW_OUTPUT_MODE_KEY, type ReviewOutputMode } from "../../lib/reviewStandard";
import { useT } from "../../state/languageStore";

/**
 * The `review_output_mode` kill switch (AI-060): structured JSON answers, or the markdown the AI
 * wrote itself before 3.15. Global rather than per workspace — it is about how well the engines
 * answer, not about a project.
 */
export function ReviewOutputModeSetting() {
  const t = useT();
  const [mode, setMode] = useState<ReviewOutputMode | null>(null);

  useEffect(() => {
    let cancelled = false;
    void getSetting(REVIEW_OUTPUT_MODE_KEY)
      // An unreadable setting is the default, which is what the backend reads it as too.
      .catch(() => null)
      .then((stored) => {
        if (!cancelled) setMode(parseReviewOutputMode(stored));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const change = async (next: string) => {
    const parsed = parseReviewOutputMode(next);
    setMode(parsed);
    await setSetting(REVIEW_OUTPUT_MODE_KEY, parsed);
  };

  return (
    <div className="mb-4 flex items-start justify-between gap-4 rounded-md border border-[var(--cf-border)] px-3 py-2.5">
      <div className="min-w-0">
        <p className="text-body font-medium">{t("settings.reviewOutputMode")}</p>
        <p className="mt-0.5 text-relaxed text-[var(--cf-text-muted)]">{t("settings.reviewOutputModeHint")}</p>
      </div>
      <Select
        size="sm"
        ariaLabel={t("settings.reviewOutputMode")}
        value={mode ?? "structured"}
        disabled={mode === null}
        onChange={(v) => void change(v)}
        options={[
          { value: "structured", label: t("settings.reviewOutputModeStructured") },
          { value: "legacy", label: t("settings.reviewOutputModeLegacy") },
        ]}
      />
    </div>
  );
}
