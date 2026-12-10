import { beforeEach, describe, expect, test, vi } from "vitest";
import type { ArchifyRendered, ArchifyStaleness, ArchifyStatus } from "../types/domain";

const installed: ArchifyStatus = { installed: true, version: "3.1.0", has_class: true, install: "npx skills add tt-a1i/archify -g" };
const page: ArchifyRendered = { view_url: "/archify-view/abc.html", html_path: "/data/view/abc.html", report: "{}" };

const archifyStatus = vi.fn((_root: string) => Promise.resolve(installed));
const archifyRender = vi.fn((_root: string, _path: string) => Promise.resolve(page));
const files = new Map<string, string>();
const readFileText = vi.fn((_root: string, path: string) => Promise.resolve(files.get(path) ?? ""));
const writeFileText = vi.fn((_root: string, path: string, text: string) => {
  files.set(path, text);
  return Promise.resolve();
});
const archifyRefine = vi.fn((_request: { rootPath: string; path: string; instruction: string; runId: string; language: string }) =>
  Promise.resolve({ document: '{"v":2}', title: "Shop", diagram_type: "architecture", rounds: 0 }),
);

const staleness = (path: string, state: ArchifyStaleness["state"], changed: string[] = []): ArchifyStaleness => ({
  path,
  state,
  revision: "7205a7b926394034fbc08776d0de460f5023d698",
  cited: 3,
  changed,
});
const archifyStale = vi.fn((_root: string, paths: readonly string[]) => Promise.resolve(paths.map((path) => staleness(path, "current"))));

vi.mock("../lib/ipc/commands", () => ({
  archifyStale: (root: string, paths: readonly string[]) => archifyStale(root, paths),
  archifyStatus: (root: string) => archifyStatus(root),
  archifyRender: (root: string, path: string) => archifyRender(root, path),
  readFileText: (root: string, path: string) => readFileText(root, path),
  writeFileText: (root: string, path: string, text: string) => writeFileText(root, path, text),
  archifyRefine: (request: { rootPath: string; path: string; instruction: string; runId: string; language: string }) => archifyRefine(request),
}));

const { useArchifyStore } = await import("./archifyStore");

beforeEach(() => {
  useArchifyStore.getState().close();
  useArchifyStore.setState({ stale: {}, staleRoot: null });
  archifyStale.mockClear();
  archifyStatus.mockClear();
  archifyRender.mockClear();
  archifyRefine.mockClear();
  writeFileText.mockClear();
  files.clear();
});

describe("archifyStore", () => {
  test("draws the document it opens", async () => {
    await useArchifyStore.getState().open("/repo", "codemap/shop-class.archify.json");
    expect(archifyRender).toHaveBeenCalledWith("/repo", "codemap/shop-class.archify.json");
    expect(useArchifyStore.getState().page).toEqual(page);
  });

  test("asks for nothing to be drawn when Archify is not installed, and says how to install it", async () => {
    archifyStatus.mockResolvedValueOnce({ ...installed, installed: false, version: "" });
    await useArchifyStore.getState().open("/repo", "a.archify.json");
    expect(archifyRender).not.toHaveBeenCalled();
    expect(useArchifyStore.getState().status?.install).toContain("npx skills add");
  });

  test("keeps Archify's own complaint when it cannot draw the document", async () => {
    archifyRender.mockRejectedValueOnce(new Error("archify could not render the diagram: bad id"));
    await useArchifyStore.getState().open("/repo", "a.archify.json");
    expect(useArchifyStore.getState().error).toBe("archify could not render the diagram: bad id");
    expect(useArchifyStore.getState().page).toBeNull();
  });

  test("a document closed while it was being drawn is not shown", async () => {
    let release: (value: ArchifyRendered) => void = () => {};
    archifyRender.mockImplementationOnce(() => new Promise((resolve) => (release = resolve)));
    const opening = useArchifyStore.getState().open("/repo", "a.archify.json");
    await Promise.resolve();
    useArchifyStore.getState().close();
    release(page);
    await opening;
    expect(useArchifyStore.getState().page).toBeNull();
    expect(useArchifyStore.getState().path).toBeNull();
  });
});

describe("adjusting with AI", () => {
  const path = "codemap/shop-architecture.archify.json";

  test("writes the version Archify accepted, draws it, and one undo brings the old one back", async () => {
    files.set(path, '{"v":1}');
    await useArchifyStore.getState().open("/repo", path);
    archifyRender.mockClear();

    expect(await useArchifyStore.getState().refine("  add the cache  ", "es")).toBe(true);
    expect(archifyRefine.mock.calls[0]![0]).toMatchObject({ rootPath: "/repo", path, instruction: "add the cache", language: "es" });
    expect(files.get(path)).toBe('{"v":2}');
    expect(useArchifyStore.getState().previous).toBe('{"v":1}');
    expect(useArchifyStore.getState().refineRunId).toBeNull();
    expect(archifyRender).toHaveBeenCalledTimes(1);

    await useArchifyStore.getState().undo();
    expect(files.get(path)).toBe('{"v":1}');
    expect(useArchifyStore.getState().previous).toBeNull();
    expect(archifyRender).toHaveBeenCalledTimes(2);
  });

  test("a refusal reaches the caller and leaves the document as it was", async () => {
    files.set(path, '{"v":1}');
    await useArchifyStore.getState().open("/repo", path);
    archifyRefine.mockRejectedValueOnce(new Error("archify would not draw this diagram: /meta"));
    await expect(useArchifyStore.getState().refine("break it", "en")).rejects.toThrow("/meta");
    expect(files.get(path)).toBe('{"v":1}');
    expect(useArchifyStore.getState().previous).toBeNull();
    expect(useArchifyStore.getState().refineRunId).toBeNull();
  });

  test("an answer for a document the user left is not written over the one now open", async () => {
    files.set(path, '{"v":1}');
    await useArchifyStore.getState().open("/repo", path);
    let answer: (value: { document: string; title: string; diagram_type: string; rounds: number }) => void = () => {};
    archifyRefine.mockImplementationOnce(() => new Promise((resolve) => (answer = resolve)));
    const refining = useArchifyStore.getState().refine("x", "en");
    await vi.waitFor(() => expect(archifyRefine).toHaveBeenCalled());
    await useArchifyStore.getState().open("/repo", "codemap/other.archify.json");
    answer({ document: '{"v":9}', title: "", diagram_type: "architecture", rounds: 0 });
    expect(await refining).toBe(false);
    expect(writeFileText).not.toHaveBeenCalled();
  });

  test("asks nothing for an empty instruction", async () => {
    await useArchifyStore.getState().open("/repo", path);
    expect(await useArchifyStore.getState().refine("   ", "en")).toBe(false);
    expect(archifyRefine).not.toHaveBeenCalled();
  });

  test("asks git about a folder's Archify documents only, and keeps what it answers by path", async () => {
    archifyStale.mockResolvedValueOnce([staleness("codemap/a.archify.json", "stale", ["api/orders.go"]), staleness("docs/b.archify.json", "current")]);
    await useArchifyStore.getState().loadStale("/repo", ["checkout.mmd", "codemap/a.archify.json", "docs/b.archify.json"]);

    expect(archifyStale).toHaveBeenCalledWith("/repo", ["codemap/a.archify.json", "docs/b.archify.json"]);
    expect(useArchifyStore.getState().stale["codemap/a.archify.json"]?.changed).toEqual(["api/orders.go"]);
    expect(useArchifyStore.getState().stale["docs/b.archify.json"]?.state).toBe("current");

    // Closing the open document is not leaving the folder: the picker still marks the others.
    useArchifyStore.getState().close();
    expect(Object.keys(useArchifyStore.getState().stale)).toHaveLength(2);
  });

  test("asks again about the one document it drew, and leaves the rest as they were", async () => {
    archifyStale.mockResolvedValueOnce([staleness("codemap/a.archify.json", "stale", ["api/orders.go"]), staleness("docs/b.archify.json", "stale", ["web/page.ts"])]);
    await useArchifyStore.getState().loadStale("/repo", ["codemap/a.archify.json", "docs/b.archify.json"]);

    await useArchifyStore.getState().open("/repo", "codemap/a.archify.json");
    await vi.waitFor(() => expect(useArchifyStore.getState().stale["codemap/a.archify.json"]?.state).toBe("current"));
    expect(archifyStale).toHaveBeenLastCalledWith("/repo", ["codemap/a.archify.json"]);
    expect(useArchifyStore.getState().stale["docs/b.archify.json"]?.state).toBe("stale");
  });

  test("forgets one folder's documents when another is asked about, and asks nothing for a folder with none", async () => {
    await useArchifyStore.getState().loadStale("/repo", ["codemap/a.archify.json"]);
    expect(useArchifyStore.getState().staleRoot).toBe("/repo");

    await useArchifyStore.getState().loadStale("/other", ["checkout.mmd"]);
    expect(useArchifyStore.getState().stale).toEqual({});
    expect(useArchifyStore.getState().staleRoot).toBe("/other");
    expect(archifyStale).toHaveBeenCalledTimes(1);
  });

  test("drops an answer for a folder that was left while git was asked", async () => {
    let answer: (value: ArchifyStaleness[]) => void = () => {};
    archifyStale.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
    const asked = useArchifyStore.getState().loadStale("/repo", ["codemap/a.archify.json"]);
    await useArchifyStore.getState().loadStale("/other", []);

    answer([staleness("codemap/a.archify.json", "stale", ["api/orders.go"])]);
    await asked;
    expect(useArchifyStore.getState().stale).toEqual({});
  });
});
