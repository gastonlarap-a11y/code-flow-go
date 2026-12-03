import { describe, expect, test } from "vitest";
import {
  clickModifiers,
  filesUnder,
  nextSelection,
  pathspecsOf,
  pathspecsOfAll,
  prunedSelection,
  visibleFileOrder,
  type ChangesSelection,
} from "./changesSelection";
import { buildFileTree, type FileTreeDir } from "./buildFileTree";
import type { FileStatusEntry } from "../types/domain";

const entry = (path: string): FileStatusEntry => ({ path, status: "modified" });
const plain = { range: false, toggle: false };
const shift = { range: true, toggle: false };
const toggle = { range: false, toggle: true };

const pick = (paths: string[], anchor = paths[0]!, focus = paths[paths.length - 1]!): ChangesSelection => ({
  section: "unstaged",
  paths,
  anchor,
  focus,
});

describe("pathspecsOf", () => {
  test("a plain path is itself", () => {
    expect(pathspecsOf("src/a.ts")).toEqual(["src/a.ts"]);
  });

  test("a rename is both of its sides, so git records it as a rename", () => {
    expect(pathspecsOf("src/old.ts → src/new.ts")).toEqual(["src/old.ts", "src/new.ts"]);
  });

  test("a set of rows becomes each real path once", () => {
    expect(pathspecsOfAll(["a.ts", "a.ts → b.ts", "b.ts"])).toEqual(["a.ts", "b.ts"]);
  });
});

describe("folders", () => {
  const tree = buildFileTree([entry("src/a.ts"), entry("src/lib/b.ts"), entry("src/lib/c.ts"), entry("README.md")]);
  const src = tree[0] as FileTreeDir;

  test("a folder stands for every file under it, at any depth", () => {
    expect(filesUnder(src).map((e) => e.path)).toEqual(["src/lib/b.ts", "src/lib/c.ts", "src/a.ts"]);
  });

  test("the on-screen order skips what a collapsed folder hides", () => {
    expect(visibleFileOrder(tree, new Set())).toEqual(["src/lib/b.ts", "src/lib/c.ts", "src/a.ts", "README.md"]);
    expect(visibleFileOrder(tree, new Set(["src/lib"]))).toEqual(["src/a.ts", "README.md"]);
  });
});

describe("clickModifiers", () => {
  const click = { shiftKey: false, metaKey: false, ctrlKey: false };

  test("⌘ toggles on macOS, where Ctrl-click means a right-click", () => {
    expect(clickModifiers({ ...click, metaKey: true }, true).toggle).toBe(true);
    expect(clickModifiers({ ...click, ctrlKey: true }, true).toggle).toBe(false);
  });

  test("Ctrl toggles elsewhere, and Shift is a range on both", () => {
    expect(clickModifiers({ ...click, ctrlKey: true }, false).toggle).toBe(true);
    expect(clickModifiers({ ...click, shiftKey: true }, false).range).toBe(true);
  });
});

describe("nextSelection", () => {
  const order = ["a", "b", "c", "d"];

  test("a plain click selects that one file", () => {
    expect(nextSelection(pick(["a", "b"]), "unstaged", "c", plain, order)).toEqual(pick(["c"]));
  });

  test("Shift selects the run from the anchor, in either direction", () => {
    expect(nextSelection(pick(["b"]), "unstaged", "d", shift, order)?.paths).toEqual(["b", "c", "d"]);
    expect(nextSelection(pick(["c"]), "unstaged", "a", shift, order)?.paths).toEqual(["a", "b", "c"]);
  });

  test("a second Shift-click re-runs from the same anchor instead of adding to the first range", () => {
    const first = nextSelection(pick(["b"]), "unstaged", "d", shift, order);
    expect(nextSelection(first, "unstaged", "a", shift, order)?.paths).toEqual(["a", "b"]);
  });

  test("the toggle modifier adds a file, and removes one already picked", () => {
    const added = nextSelection(pick(["a"]), "unstaged", "c", toggle, order);
    expect(added).toEqual({ section: "unstaged", paths: ["a", "c"], anchor: "c", focus: "c" });

    const removed = nextSelection(added, "unstaged", "c", toggle, order);
    expect(removed).toEqual({ section: "unstaged", paths: ["a"], anchor: "a", focus: "a" });
  });

  test("toggling off the last file leaves nothing selected", () => {
    expect(nextSelection(pick(["a"]), "unstaged", "a", toggle, order)).toBeNull();
  });

  test("a click in the other list starts over, whatever the modifiers", () => {
    expect(nextSelection(pick(["a", "b"]), "staged", "x", shift, ["x"])).toEqual({
      section: "staged",
      paths: ["x"],
      anchor: "x",
      focus: "x",
    });
  });

  test("a range whose anchor is no longer listed falls back to a plain click", () => {
    expect(nextSelection(pick(["gone"]), "unstaged", "c", shift, order)?.paths).toEqual(["c"]);
  });
});

describe("prunedSelection", () => {
  test("an intact selection is returned as is, so nothing re-renders for it", () => {
    const selection = pick(["a", "b"]);
    expect(prunedSelection(selection, new Set(["a", "b", "c"]))).toBe(selection);
  });

  test("files that left the list leave the selection, and focus moves to what is left", () => {
    expect(prunedSelection(pick(["a", "b"], "a", "b"), new Set(["a"]))).toEqual(pick(["a"], "a", "a"));
  });

  test("a selection whose files all left is no selection", () => {
    expect(prunedSelection(pick(["a"]), new Set())).toBeNull();
  });
});
