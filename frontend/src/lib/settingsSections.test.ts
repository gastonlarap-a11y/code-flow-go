import { describe, expect, it } from "vitest";
import { SETTINGS_SECTIONS, sectionsInGroup } from "./settingsSections";

describe("settings sections", () => {
  it("declares each section once", () => {
    const ids = SETTINGS_SECTIONS.map((s) => s.id);
    expect(new Set(ids).size).toBe(ids.length);
  });

  it("keeps the global sections before the active workspace's, as the nav draws them", () => {
    const groups = SETTINGS_SECTIONS.map((s) => s.group);
    expect(groups).toEqual([...sectionsInGroup("global"), ...sectionsInGroup("workspace")].map((s) => s.group));
  });

  it("offers Requirements and Updates — the two the command bar's own copy was missing or burying", () => {
    const global = sectionsInGroup("global").map((s) => s.id);
    expect(global).toContain("requirements");
    expect(global).toContain("updates");
  });
});
