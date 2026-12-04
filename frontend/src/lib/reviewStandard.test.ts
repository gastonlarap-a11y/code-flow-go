import { describe, expect, it } from "vitest";

import { carriesOwnOutputFormat, parseReviewLanguage, parseReviewOutputMode, parseReviewVerification } from "./reviewStandard";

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

// The backend reads an unknown language as Spanish too (`ai.Router.ReviewLanguage`).
describe("parseReviewLanguage", () => {
  it.each([
    [null, "es"],
    ["", "es"],
    ["es", "es"],
    [" EN ", "en"],
    ["pt", "pt"],
    ["tlh", "es"],
  ] as const)("%s → %s", (stored, language) => {
    expect(parseReviewLanguage(stored)).toBe(language);
  });
});

// The backend turns the pass off for `off` and nothing else (`ai.Router.VerifiesReviews`).
describe("parseReviewVerification", () => {
  it.each([
    [null, "on"],
    ["", "on"],
    ["on", "on"],
    ["anything", "on"],
    [" OFF ", "off"],
  ] as const)("%s → %s", (stored, mode) => {
    expect(parseReviewVerification(stored)).toBe(mode);
  });
});
