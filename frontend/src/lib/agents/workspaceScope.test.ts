import { describe, expect, it } from "vitest";
import { inWorkspace } from "./workspaceScope";

describe("inWorkspace", () => {
  it("shows a console of the workspace in view and hides another's", () => {
    expect(inWorkspace({ workspaceId: "flow" }, "flow")).toBe(true);
    expect(inWorkspace({ workspaceId: "other" }, "flow")).toBe(false);
  });

  it("shows a console of no workspace everywhere, and every console with none in view", () => {
    expect(inWorkspace({ workspaceId: null }, "flow")).toBe(true);
    expect(inWorkspace({}, "flow")).toBe(true);
    expect(inWorkspace({ workspaceId: "other" }, null)).toBe(true);
  });
});
