import { describe, expect, it } from "vitest";
import { parseAgentTransport } from "./agentTransport";

describe("parseAgentTransport", () => {
  it.each([
    [null, "cli"],
    ["", "cli"],
    ["cli", "cli"],
    ["something else", "cli"],
    ["acp", "acp"],
    [" ACP ", "acp"],
  ] as const)("reads %j as %s", (stored, expected) => {
    expect(parseAgentTransport(stored)).toBe(expected);
  });
});
