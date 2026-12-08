import { describe, expect, it } from "vitest";
import { pressRailButton } from "./sidePanel";

describe("pressRailButton", () => {
  it("folds the column when the panel on screen is pressed again", () => {
    expect(pressRailButton({ panel: "files", open: true }, "files")).toEqual({ panel: "files", open: false });
  });

  it("switches panel without folding when another one is pressed", () => {
    expect(pressRailButton({ panel: "files", open: true }, "search")).toEqual({ panel: "search", open: true });
  });

  it("opens a folded column on whichever panel was pressed", () => {
    expect(pressRailButton({ panel: "files", open: false }, "files")).toEqual({ panel: "files", open: true });
    expect(pressRailButton({ panel: "files", open: false }, "debug")).toEqual({ panel: "debug", open: true });
  });
});
