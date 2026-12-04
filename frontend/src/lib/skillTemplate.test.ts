import { describe, expect, it } from "vitest";
import { skillTemplate, withoutFrontmatter } from "./skillTemplate";

describe("skillTemplate", () => {
  it("names the skill after its folder", () => {
    expect(skillTemplate("release-notes")).toMatch(/^---\nname: release-notes\n/);
  });

  it("previews only the body", () => {
    expect(withoutFrontmatter(skillTemplate("x"))).toBe("\n# x\n\nInstructions for the model…\n");
    expect(withoutFrontmatter("# no frontmatter\n---\n")).toBe("# no frontmatter\n---\n");
  });
});
