import { describe, expect, it } from "vitest";
import { hasConflictMarkers } from "./conflictMarkers";

describe("hasConflictMarkers", () => {
  it("finds a region left for the user", () => {
    expect(hasConflictMarkers("a\n<<<<<<< OURS\nx\n=======\ny\n>>>>>>> THEIRS\nb")).toBe(true);
  });

  it("finds a bare marker line", () => {
    expect(hasConflictMarkers("a\n<<<<<<<\nb")).toBe(true);
  });

  it("ignores the same characters inside a line", () => {
    expect(hasConflictMarkers('const arrow = "<<<<<<< not a marker";')).toBe(false);
  });

  it("passes a clean file", () => {
    expect(hasConflictMarkers("package main\n\nfunc main() {}\n")).toBe(false);
  });
});
