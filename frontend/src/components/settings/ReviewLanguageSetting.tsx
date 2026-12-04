import { useEffect, useState } from "react";
import { Select } from "../common/Select";
import { getSetting, setSetting } from "../../lib/ipc/commands";
import { parseReviewLanguage, REVIEW_LANGUAGE_KEY, REVIEW_LANGUAGES, type ReviewLanguage } from "../../lib/reviewStandard";
import { useT } from "../../state/languageStore";

/**
 * The language reviews are written in (REVIEW-053). Global, and separate from the app's own
 * language: a review is read by whoever opens the pull request, not only by who ran it.
 *
 * It changes the AI's sentences and nothing else — the headings and labels of a finding are the
 * same in every language, because they are what CodeFlow reads a review back by.
 */
export function ReviewLanguageSetting() {
  const t = useT();
  const [language, setLanguage] = useState<ReviewLanguage | null>(null);

  useEffect(() => {
    let cancelled = false;
    void getSetting(REVIEW_LANGUAGE_KEY)
      // An unreadable setting is the default, which is what the backend reads it as too.
      .catch(() => null)
      .then((stored) => {
        if (!cancelled) setLanguage(parseReviewLanguage(stored));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const change = async (next: string) => {
    const parsed = parseReviewLanguage(next);
    setLanguage(parsed);
    await setSetting(REVIEW_LANGUAGE_KEY, parsed);
  };

  return (
    <div className="mb-4 flex items-start justify-between gap-4 rounded-md border border-[var(--cf-border)] px-3 py-2.5">
      <div className="min-w-0">
        <p className="text-body font-medium">{t("settings.reviewLanguage")}</p>
        <p className="mt-0.5 text-relaxed text-[var(--cf-text-muted)]">{t("settings.reviewLanguageHint")}</p>
      </div>
      <Select
        size="sm"
        ariaLabel={t("settings.reviewLanguage")}
        value={language ?? "es"}
        disabled={language === null}
        onChange={(v) => void change(v)}
        options={REVIEW_LANGUAGES.map((code) => ({ value: code, label: t(`settings.reviewLanguage.${code}`) }))}
      />
    </div>
  );
}
