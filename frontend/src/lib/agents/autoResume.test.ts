import { describe, expect, it } from "vitest";
import { parseAutoResume } from "./autoResume";

describe("parseAutoResume", () => {
  it.each([
    [null, "on"],
    ["", "on"],
    ["on", "on"],
    ["something else", "on"],
    ["off", "off"],
    [" OFF ", "off"],
  ] as const)("reads %j as %s", (stored, expected) => {
    expect(parseAutoResume(stored)).toBe(expected);
  });
});
