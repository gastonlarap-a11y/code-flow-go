// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { AnalysisFinding } from "../../lib/parseAnalysis";
import { translate } from "../../state/languageStore";
import { FindingCard } from "./FindingCard";
import { isDismissed, statesOf } from "./useFindingMarks";

// The card's "fix with AI" hook reaches Go through this module; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  resolveFindingWithAi: vi.fn(),
  getReviewRun: vi.fn(),
  markReviewFinding: vi.fn(),
}));

const finding: AnalysisFinding = {
  id: "F-001",
  severity: "warning",
  severityLabel: "Mayor",
  type: "Bug",
  category: "missing-timeout",
  subtitle: "La llamada no tiene timeout",
  location: null,
  why: "Puede colgarse.",
  suggestion: "Añadir un timeout.",
  exampleLang: "",
  exampleCode: "",
  confidence: 70,
};

afterEach(cleanup);

// REVIEW-046: a finding is set aside from its own card, where it is being read.
describe("marking a finding from its card", () => {
  it("offers nothing where there is no saved review to mark", () => {
    render(<FindingCard finding={finding} defaultOpen />);

    expect(screen.queryByRole("button", { name: translate("finding.markFalse") })).toBeNull();
    expect(screen.queryByRole("button", { name: translate("finding.markIgnored") })).toBeNull();
  });

  it("marks it a false positive or ignored", async () => {
    const onMark = vi.fn();
    render(<FindingCard finding={finding} defaultOpen onMark={onMark} />);

    await userEvent.click(screen.getByRole("button", { name: translate("finding.markFalse") }));
    await userEvent.click(screen.getByRole("button", { name: translate("finding.markIgnored") }));

    expect(onMark.mock.calls).toEqual([["falso_positivo"], ["ignorado"]]);
  });

  it("says what a set-aside finding is, and offers to take it back instead", async () => {
    const onMark = vi.fn();
    render(<FindingCard finding={finding} defaultOpen estado="falso_positivo" onMark={onMark} />);

    expect(screen.getByText(translate("finding.markedFalse"))).toBeTruthy();
    expect(screen.queryByRole("button", { name: translate("finding.markFalse") })).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: translate("finding.unmark") }));
    expect(onMark).toHaveBeenCalledWith("abierto");
  });

  it("does not label a finding that is merely posted or open", () => {
    render(<FindingCard finding={finding} defaultOpen estado="posteado" onMark={vi.fn()} />);

    // The chip and the button share their words, so the tell is which action is on offer.
    expect(screen.queryByRole("button", { name: translate("finding.unmark") })).toBeNull();
    expect(screen.queryByText(translate("finding.markedIgnored"))).toBeNull();
    expect(screen.getByRole("button", { name: translate("finding.markFalse") })).toBeTruthy();
  });
});

describe("reading a saved review's states", () => {
  it("maps each finding id to its state", () => {
    const stored = JSON.stringify([
      { id: "F-001", estado: "falso_positivo", categoria: "x" },
      { id: "F-002", estado: "abierto" },
    ]);

    expect(statesOf(stored)).toEqual({ "F-001": "falso_positivo", "F-002": "abierto" });
  });

  it.each([
    ["not JSON", "{nope"],
    ["not an array", '{"id":"F-001","estado":"abierto"}'],
    ["rows without the two fields", '[null, 3, {"id":"F-001"}, {"estado":"abierto"}]'],
  ])("reads %s as nothing marked", (_name, stored) => {
    expect(statesOf(stored)).toEqual({});
  });

  it("counts only the two marks a person sets as dismissed", () => {
    expect(["falso_positivo", "ignorado", "abierto", "posteado", "resuelto", undefined].map(isDismissed)).toEqual([
      true,
      true,
      false,
      false,
      false,
      false,
    ]);
  });
});
