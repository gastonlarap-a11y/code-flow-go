import { describe, expect, it } from "vitest";
import { agentRoleOptions, isStepRole } from "./agentRoles";
import { STEP_ROLES } from "./pipelines";

describe("agentRoleOptions", () => {
  it("offers no role first, then every role a pipeline's step can ask for", () => {
    expect(agentRoleOptions("").map((o) => o.value)).toEqual(["", ...STEP_ROLES]);
    expect(agentRoleOptions("qa").map((o) => o.value)).toEqual(["", ...STEP_ROLES]);
  });

  it("keeps a role written as free text choosable, unlabelled", () => {
    const options = agentRoleOptions("Writes the specs");
    expect(options.at(-1)).toEqual({ value: "Writes the specs" });
    expect(options).toHaveLength(STEP_ROLES.length + 2);
  });
});

describe("isStepRole", () => {
  it.each([
    ["reviewer", true],
    [" Reviewer ", true],
    ["", false],
    ["Writes the specs", false],
  ])("%j → %s", (role, expected) => {
    expect(isStepRole(role)).toBe(expected);
  });
});
