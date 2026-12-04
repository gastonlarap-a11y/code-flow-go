import { TriangleAlert } from "lucide-react";
import { carriesOwnOutputFormat } from "../../lib/reviewStandard";
import { useT } from "../../state/languageStore";

/**
 * Shown above a review standard that still spells out the markdown output format — the backend
 * routes it down the unvalidated markdown path (`ai.CarriesOwnOutputFormat`), and nothing else on
 * screen would say why its reviews do not get validated findings.
 */
export function OwnOutputFormatNotice({ standard }: { standard: string }) {
  const t = useT();
  if (!carriesOwnOutputFormat(standard)) return null;

  return (
    <div
      role="status"
      className="mb-2 flex items-start gap-2 rounded-md border border-[var(--cf-warning)] bg-[color-mix(in_srgb,var(--cf-warning)_8%,transparent)] px-2.5 py-2"
    >
      <TriangleAlert size={14} className="mt-0.5 shrink-0 text-[var(--cf-warning)]" aria-hidden />
      <div className="min-w-0">
        <p className="text-body font-medium">{t("settings.legacyFormatTitle")}</p>
        <p className="text-relaxed text-[var(--cf-text-muted)]">{t("settings.legacyFormatBody")}</p>
      </div>
    </div>
  );
}
