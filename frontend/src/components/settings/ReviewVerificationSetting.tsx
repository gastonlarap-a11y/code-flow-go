import { useEffect, useState } from "react";
import { Select } from "../common/Select";
import { getSetting, setSetting } from "../../lib/ipc/commands";
import {
  parseReviewVerification,
  REVIEW_VERIFICATION_KEY,
  type ReviewVerification,
} from "../../lib/reviewStandard";
import { useT } from "../../state/languageStore";

/**
 * The `review_verification` switch (REVIEW-042): whether a pull-request review's serious findings
 * get a second pass whose only job is to refute them. Global, like the output mode beside it — it
 * trades one more model run for fewer false positives, which is a call about cost, not a project.
 */
export function ReviewVerificationSetting() {
  const t = useT();
  const [mode, setMode] = useState<ReviewVerification | null>(null);

  useEffect(() => {
    let cancelled = false;
    void getSetting(REVIEW_VERIFICATION_KEY)
      // An unreadable setting is the default, which is what the backend reads it as too.
      .catch(() => null)
      .then((stored) => {
        if (!cancelled) setMode(parseReviewVerification(stored));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const change = async (next: string) => {
    const parsed = parseReviewVerification(next);
    setMode(parsed);
    await setSetting(REVIEW_VERIFICATION_KEY, parsed);
  };

  return (
    <div className="mb-4 flex items-start justify-between gap-4 rounded-md border border-[var(--cf-border)] px-3 py-2.5">
      <div className="min-w-0">
        <p className="text-body font-medium">{t("settings.reviewVerification")}</p>
        <p className="mt-0.5 text-relaxed text-[var(--cf-text-muted)]">{t("settings.reviewVerificationHint")}</p>
      </div>
      <Select
        size="sm"
        ariaLabel={t("settings.reviewVerification")}
        value={mode ?? "on"}
        disabled={mode === null}
        onChange={(v) => void change(v)}
        options={[
          { value: "on", label: t("settings.reviewVerificationOn") },
          { value: "off", label: t("settings.reviewVerificationOff") },
        ]}
      />
    </div>
  );
}
