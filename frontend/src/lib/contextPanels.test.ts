import { describe, expect, it } from "vitest";
import { hasContextPanel, MODULE_PANEL, OWN_SIDE_COLUMN } from "./contextPanels";

// UX-REDESIGN IV.14: one side column per view.
describe("which side column each view has", () => {
  it("keeps the repository's column for the views with none of their own", () => {
    expect(MODULE_PANEL.graph).toBe("repo");
    expect(MODULE_PANEL.review).toBe("repo");
  });

  it("gives Changes and the editor their own column only, with the repository as one of its panels", () => {
    for (const view of ["changes", "editor"] as const) {
      expect(MODULE_PANEL[view]).toBeNull();
      expect(OWN_SIDE_COLUMN.has(view)).toBe(true);
      expect(hasContextPanel(view), "the status bar's toggle and ⌘B still fold it").toBe(true);
    }
  });

  it("says there is none where there is none", () => {
    expect(hasContextPanel("home")).toBe(false);
    expect(hasContextPanel("diagram")).toBe(false);
  });
});
