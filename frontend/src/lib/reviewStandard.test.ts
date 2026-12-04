import { describe, expect, it } from "vitest";

import { carriesOwnOutputFormat, parseReviewOutputMode } from "./reviewStandard";

describe("carriesOwnOutputFormat", () => {
  it("recognises a pre-3.15 findings format", () => {
    expect(carriesOwnOutputFormat("Lenses…\n📈 CALIDAD: Fiabilidad={A-E}")).toBe(true);
  });

  it("recognises a pre-3.15 ticket format", () => {
    expect(carriesOwnOutputFormat("## VEREDICTO DE COBERTURA\nRelevancia:")).toBe(true);
  });

  it("leaves a lenses-only standard alone", () => {
    expect(carriesOwnOutputFormat("## Review lenses\n1. Correctness")).toBe(false);
  });
});

describe("parseReviewOutputMode", () => {
  it.each([
    [null, "structured"],
    ["", "structured"],
    ["structured", "structured"],
    [" Legacy ", "legacy"],
  ] as const)("%s → %s", (stored, mode) => {
    expect(parseReviewOutputMode(stored)).toBe(mode);
  });
});
