import { describe, expect, it } from "vitest";
import { listKey } from "./listKeys";

describe("listKey", () => {
  it("moves down and up a row, wrapping round both ends", () => {
    expect(listKey("ArrowDown", false, 0, 3)).toEqual({ kind: "move", index: 1 });
    expect(listKey("ArrowDown", false, 2, 3)).toEqual({ kind: "move", index: 0 });
    expect(listKey("ArrowUp", false, 1, 3)).toEqual({ kind: "move", index: 0 });
    expect(listKey("ArrowUp", false, 0, 3)).toEqual({ kind: "move", index: 2 });
  });

  it("jumps to the first and last rows with the modifier", () => {
    expect(listKey("ArrowDown", true, 0, 5)).toEqual({ kind: "move", index: 4 });
    expect(listKey("ArrowUp", true, 3, 5)).toEqual({ kind: "move", index: 0 });
  });

  it("picks the highlighted row, never past the end of a list that shrank", () => {
    expect(listKey("Enter", false, 1, 3)).toEqual({ kind: "pick", index: 1 });
    expect(listKey("Enter", false, 7, 3)).toEqual({ kind: "pick", index: 2 });
  });

  it("does nothing on an empty list, and leaves every other key to the field", () => {
    expect(listKey("Enter", false, 0, 0)).toBeNull();
    expect(listKey("ArrowDown", false, 0, 0)).toBeNull();
    expect(listKey("Home", false, 2, 3)).toBeNull();
    expect(listKey("End", false, 0, 3)).toBeNull();
    expect(listKey("a", false, 0, 3)).toBeNull();
  });
});
