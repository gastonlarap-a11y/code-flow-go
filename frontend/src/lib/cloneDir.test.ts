import { beforeEach, describe, expect, it, vi } from "vitest";

// The one module that reaches Go.
vi.mock("./ipc/commands", () => ({
  defaultCloneDir: vi.fn(() => Promise.resolve("/Users/me/CodeFlow/repos")),
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
}));

const api = vi.mocked(await import("./ipc/commands"));
const { cloneDestination, cloneDirFor, cloneDirKey, deriveRepoName, rememberCloneDir } = await import("./cloneDir");

beforeEach(() => vi.clearAllMocks());

describe("cloneDirFor", () => {
  it("uses the app-wide default until the workspace chose a folder", async () => {
    expect(await cloneDirFor("ws-1")).toBe("/Users/me/CodeFlow/repos");
    expect(api.getSetting).toHaveBeenCalledWith("clone_dir:ws-1");
  });

  it("uses the workspace's own folder once remembered", async () => {
    api.getSetting.mockResolvedValueOnce("/Users/me/Documents/Git/achs");
    expect(await cloneDirFor("ws-1")).toBe("/Users/me/Documents/Git/achs");
  });

  it("remembers per workspace", async () => {
    await rememberCloneDir("ws-2", "/w");
    expect(api.setSetting).toHaveBeenCalledWith(cloneDirKey("ws-2"), "/w");
  });
});

describe("clone names", () => {
  it.each([
    ["https://achsdev.visualstudio.com/Ficha%20Clinica%20-%20Coding%20Discovery/_git/AI.Harness.Informes", "AI.Harness.Informes"],
    ["https://dev.azure.com/org/Proj/_git/My%20Repo", "My Repo"],
    ["https://github.com/user/repo.git/", "repo"],
    ["https://host/100%", "100%"],
    ["", "repo"],
  ])("%s → %s", (url, want) => {
    expect(deriveRepoName(url)).toBe(want);
  });

  it("joins without doubling the separator", () => {
    expect(cloneDestination("/a/b/", "r")).toBe("/a/b/r");
    expect(cloneDestination("", "r")).toBe("");
  });
});
