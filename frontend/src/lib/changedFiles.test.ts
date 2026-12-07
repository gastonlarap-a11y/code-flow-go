import { describe, expect, it } from "vitest";
import { changedPath, changedTree, filesInOrder, lineCounts, shownFile } from "./changedFiles";
import type { FileDiffInfo } from "../types/domain";

const file = (path: string, status = "modified", lines: string[] = []): FileDiffInfo => ({
  old_path: status === "added" ? null : path,
  new_path: status === "deleted" ? null : path,
  status,
  hunks: [
    {
      header: "@@",
      lines: lines.map((origin, index) => ({ origin, content: "x", old_lineno: index + 1, new_lineno: index + 1 })),
    },
  ],
});

describe("changedPath", () => {
  it("is where the file is now, or where it was once it is gone", () => {
    expect(changedPath(file("src/a.ts"))).toBe("src/a.ts");
    expect(changedPath(file("src/gone.ts", "deleted"))).toBe("src/gone.ts");
    expect(changedPath({ old_path: null, new_path: null, status: "modified", hunks: [] })).toBe("");
  });
});

describe("the tree of a diff", () => {
  const files = [file("z.md"), file("src/b.ts", "added"), file("src/app/a.ts"), file("docs/x.md", "deleted")];
  const tree = changedTree(files);

  it("files each path under its folders, folders first", () => {
    expect(tree.map((node) => node.name)).toEqual(["docs", "src", "z.md"]);
    expect(filesInOrder(tree)).toEqual(["docs/x.md", "src/app/a.ts", "src/b.ts", "z.md"]);
  });

  it("shows the first file drawn until one is picked", () => {
    expect(changedPath(shownFile(files, tree, null)!)).toBe("docs/x.md");
    expect(changedPath(shownFile(files, tree, "src/b.ts")!)).toBe("src/b.ts");
  });

  it("falls back to the first file when the picked one left the diff", () => {
    expect(changedPath(shownFile(files, tree, "src/removed-since.ts")!)).toBe("docs/x.md");
  });

  it("shows nothing for an empty diff", () => {
    expect(shownFile([], [], "src/b.ts")).toBeNull();
  });
});

describe("lineCounts", () => {
  it("counts added and removed lines and leaves context out", () => {
    expect(lineCounts(file("a.ts", "modified", ["+", "+", "-", " "]))).toEqual({ added: 2, removed: 1 });
    expect(lineCounts(file("a.ts"))).toEqual({ added: 0, removed: 0 });
  });
});
