import { beforeEach, describe, expect, it, vi } from "vitest";
import type { AgentCliStatus } from "../types/domain";

// The one module that reaches Go; the agents store and the toasts are stood in for.
vi.mock("../lib/ipc/commands", () => ({
  agentCliStatus: vi.fn(),
  agentCliUpdate: vi.fn(),
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
}));
const cliUpdated = vi.fn();
vi.mock("./agentsStore", () => ({ useAgentsStore: { getState: () => ({ cliUpdated }) } }));
const toasts: Array<{ message: string; type: string }> = [];
vi.mock("./toastStore", () => ({
  useToastStore: { getState: () => ({ pushToast: (message: string, type: string) => toasts.push({ message, type }) }) },
}));

const api = vi.mocked(await import("../lib/ipc/commands"));
const { useAgentCliStore } = await import("./agentCliStore");

function cli(id: string, version: string, latest: string | null): AgentCliStatus {
  return {
    id,
    name: id,
    installed: true,
    path: `/b/${id}`,
    method: "npm",
    version,
    latest,
    outdated: latest !== null && latest !== version,
    self_updating: false,
    can_update: true,
    other_installs: [],
  };
}

beforeEach(() => {
  vi.clearAllMocks();
  toasts.length = 0;
  useAgentCliStore.setState({ mode: "auto", statuses: [], checking: false, updating: null, known: {}, lastCheckedAt: null });
});

describe("agentCliStore", () => {
  it("in auto, updates an outdated CLI and passes the new version on to the open consoles", async () => {
    api.agentCliStatus
      .mockResolvedValueOnce([cli("codex", "0.153.2", "0.175.0"), cli("claude", "2.1.337", "2.1.337")])
      .mockResolvedValueOnce([cli("codex", "0.175.0", "0.175.0"), cli("claude", "2.1.337", "2.1.337")]);
    api.agentCliUpdate.mockResolvedValue({ id: "codex", before: "0.153.2", after: "0.175.0", ok: true, message: null });

    await useAgentCliStore.getState().check();

    expect(api.agentCliUpdate).toHaveBeenCalledTimes(1);
    expect(api.agentCliUpdate).toHaveBeenCalledWith("codex");
    expect(toasts).toEqual([expect.objectContaining({ type: "success" }) as unknown]);
    expect(toasts[0]!.message).toContain("0.175.0");
    expect(cliUpdated).toHaveBeenCalledTimes(1);
    expect(cliUpdated).toHaveBeenCalledWith("codex", "0.175.0");
  });

  it("in notify, says so and updates nothing", async () => {
    useAgentCliStore.setState({ mode: "notify" });
    api.agentCliStatus.mockResolvedValue([cli("codex", "0.153.2", "0.175.0")]);

    await useAgentCliStore.getState().check();

    expect(api.agentCliUpdate).not.toHaveBeenCalled();
    expect(toasts).toHaveLength(1);
    expect(toasts[0]!.type).toBe("info");
  });

  it("off does not even look, unless asked; a look updates nothing", async () => {
    useAgentCliStore.setState({ mode: "off" });
    await useAgentCliStore.getState().check();
    expect(api.agentCliStatus).not.toHaveBeenCalled();

    api.agentCliStatus.mockResolvedValue([cli("codex", "0.153.2", "0.175.0")]);
    await useAgentCliStore.getState().check(true);
    expect(api.agentCliStatus).toHaveBeenCalledTimes(1);
    expect(api.agentCliUpdate).not.toHaveBeenCalled();
  });

  it("notices a CLI that updated itself between two checks", async () => {
    api.agentCliStatus
      .mockResolvedValueOnce([cli("agy", "1.5.27", null)])
      .mockResolvedValueOnce([cli("agy", "1.5.28", null)]);

    await useAgentCliStore.getState().check();
    expect(cliUpdated).not.toHaveBeenCalled();
    await useAgentCliStore.getState().check();

    expect(cliUpdated).toHaveBeenCalledWith("agy", "1.5.28");
  });

  it("a failed update says why, and an automatic check that cannot look stays quiet", async () => {
    api.agentCliStatus.mockResolvedValue([cli("codex", "0.153.2", "0.175.0")]);
    api.agentCliUpdate.mockResolvedValue({ id: "codex", before: "0.153.2", after: "0.153.2", ok: false, message: "Download failed" });
    await useAgentCliStore.getState().check();
    expect(toasts).toHaveLength(1);
    expect(toasts[0]!.type).toBe("error");
    expect(toasts[0]!.message).toContain("Download failed");

    toasts.length = 0;
    api.agentCliStatus.mockRejectedValueOnce(new Error("offline"));
    await useAgentCliStore.getState().check();
    expect(toasts).toHaveLength(0);
  });
});
