import { describe, expect, it } from "vitest";
import { absolutePath, parentOf } from "./fileTreeMenu";

describe("the paths the explorer's menu hands out", () => {
  it("joins a repo-relative path with the repository's own separator", () => {
    expect(absolutePath("/Users/me/repo", "src/main.go")).toBe("/Users/me/repo/src/main.go");
    expect(absolutePath("/Users/me/repo/", "a")).toBe("/Users/me/repo/a");
    expect(absolutePath("C:\\work\\repo", "src/main.go")).toBe("C:\\work\\repo\\src\\main.go");
    expect(absolutePath("/Users/me/repo", "")).toBe("/Users/me/repo");
  });

  it("names the folder an entry is in", () => {
    expect(parentOf("src/lib/a.ts")).toBe("src/lib");
    expect(parentOf("a.ts")).toBe("");
  });
});
