import { beforeEach, describe, expect, test, vi } from "vitest";
import { getSetting, setSetting } from "../lib/ipc/commands";
import { useUsageStore } from "./usageStore";

// The store reaches Go through this module; every call here is a stub.
vi.mock("../lib/ipc/commands", () => ({
  getSetting: vi.fn(),
  setSetting: vi.fn(),
  usageSnapshot: vi.fn(),
}));

const stored = vi.mocked(getSetting);
const write = vi.mocked(setSetting);

beforeEach(() => {
  vi.clearAllMocks();
  useUsageStore.setState({ headline: { provider: "claude", window: "session" } });
});

describe("which window the usage pill shows (USAGE-010)", () => {
  test("is Claude's session until the person says otherwise", async () => {
    stored.mockResolvedValue(null);

    await useUsageStore.getState().loadHeadline();

    expect(stored).toHaveBeenCalledWith("usage_headline");
    expect(useUsageStore.getState().headline).toEqual({ provider: "claude", window: "session" });
  });

  test("is what was stored, and the default when the setting cannot be read", async () => {
    stored.mockResolvedValue("any:highest");
    await useUsageStore.getState().loadHeadline();
    expect(useUsageStore.getState().headline).toEqual({ provider: "any", window: "highest" });

    stored.mockRejectedValue(new Error("locked"));
    await useUsageStore.getState().loadHeadline();
    expect(useUsageStore.getState().headline).toEqual({ provider: "claude", window: "session" });
  });

  test("a choice is stored as provider:window", async () => {
    write.mockResolvedValue(undefined);

    await useUsageStore.getState().setHeadline({ provider: "codex", window: "week" });

    expect(write).toHaveBeenCalledWith("usage_headline", "codex:week");
    expect(useUsageStore.getState().headline).toEqual({ provider: "codex", window: "week" });
  });

  test("a choice that could not be stored is not kept", async () => {
    write.mockRejectedValue(new Error("disk full"));

    await expect(useUsageStore.getState().setHeadline({ provider: "codex", window: "week" })).rejects.toThrow("disk full");

    expect(useUsageStore.getState().headline).toEqual({ provider: "claude", window: "session" });
  });
});
