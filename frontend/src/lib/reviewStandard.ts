/**
 * Whether a stored review standard still spells out the markdown output format itself — every
 * customised standard written before 3.15. The backend routes such a standard down the old
 * markdown path (`ai.CarriesOwnOutputFormat`), and this is the same test, so Settings can say so.
 */
export function carriesOwnOutputFormat(standard: string): boolean {
  return standard.includes("📈 CALIDAD") || standard.includes("VEREDICTO DE COBERTURA");
}

/** The values of the `review_output_mode` setting; blank reads as structured. */
export type ReviewOutputMode = "structured" | "legacy";

export const REVIEW_OUTPUT_MODE_KEY = "review_output_mode";

export function parseReviewOutputMode(stored: string | null): ReviewOutputMode {
  return stored?.trim().toLowerCase() === "legacy" ? "legacy" : "structured";
}
