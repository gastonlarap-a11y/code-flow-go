import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../lib/ipc/commands", () => ({
  dbmlIntrospectDatabase: vi.fn(),
  getSetting: vi.fn(),
  setSetting: vi.fn(() => Promise.resolve()),
}));

const api = vi.mocked(await import("../lib/ipc/commands"));
const { useDbBrowserStore, resetConsolePersistence, SAVE_DELAY_MS } = await import("./dbBrowserStore");

const consoles = () =>
  useDbBrowserStore.getState().tabs.flatMap((tab) => (tab.kind === "console" ? [{ connectionId: tab.connectionId, sql: tab.sql, number: tab.number }] : []));

beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  resetConsolePersistence();
  useDbBrowserStore.setState({ tabs: [], activeId: null, schemas: {} });
});

afterEach(() => {
  vi.useRealTimers();
});

describe("the SQL consoles", () => {
  it("are numbered per connection, so two of one connection read apart", () => {
    const { openConsole } = useDbBrowserStore.getState();
    openConsole("c1");
    openConsole("c1");
    openConsole("c2", "SELECT 1");
    expect(consoles()).toEqual([
      { connectionId: "c1", sql: "", number: 1 },
      { connectionId: "c1", sql: "", number: 2 },
      { connectionId: "c2", sql: "SELECT 1", number: 1 },
    ]);
  });

  it("come back with their text, once per connection", async () => {
    api.getSetting.mockResolvedValue(JSON.stringify(["SELECT * FROM orders", "SELECT 2"]));
    await useDbBrowserStore.getState().restoreConsoles(["c1"]);
    await useDbBrowserStore.getState().restoreConsoles(["c1"]);

    expect(api.getSetting).toHaveBeenCalledTimes(1);
    expect(api.getSetting).toHaveBeenCalledWith("db-consoles:c1");
    expect(consoles().map((c) => [c.sql, c.number])).toEqual([["SELECT * FROM orders", 1], ["SELECT 2", 2]]);
    expect(useDbBrowserStore.getState().activeId).not.toBeNull();
  });

  it("save what is typed a moment after the typing stops, and what is left after a close", async () => {
    api.getSetting.mockResolvedValue(null);
    await useDbBrowserStore.getState().restoreConsoles(["c1"]);
    const { openConsole, setSql } = useDbBrowserStore.getState();
    openConsole("c1");
    openConsole("c1");
    const [first, second] = useDbBrowserStore.getState().tabs;

    setSql(first!.id, "SELECT");
    setSql(first!.id, "SELECT 1");
    expect(api.setSetting).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(SAVE_DELAY_MS);
    expect(api.setSetting).toHaveBeenCalledTimes(1);
    expect(api.setSetting).toHaveBeenLastCalledWith("db-consoles:c1", JSON.stringify(["SELECT 1", ""]));

    useDbBrowserStore.getState().close(second!.id);
    await vi.advanceTimersByTimeAsync(SAVE_DELAY_MS);
    expect(api.setSetting).toHaveBeenLastCalledWith("db-consoles:c1", JSON.stringify(["SELECT 1"]));
  });

  it("are not written over when what was saved could not be read", async () => {
    api.getSetting.mockRejectedValue(new Error("database is locked"));
    vi.spyOn(console, "error").mockImplementation(() => {});
    await useDbBrowserStore.getState().restoreConsoles(["c1"]);
    useDbBrowserStore.getState().openConsole("c1", "SELECT 1");
    await vi.advanceTimersByTimeAsync(SAVE_DELAY_MS);
    expect(api.setSetting).not.toHaveBeenCalled();
  });

  it("ignore a saved value that is not a list of texts", async () => {
    api.getSetting.mockResolvedValue('{"not":"a list"}');
    await useDbBrowserStore.getState().restoreConsoles(["c1"]);
    expect(consoles()).toEqual([]);
  });

  it("stop being saved once their connection is forgotten", async () => {
    api.getSetting.mockResolvedValue(null);
    await useDbBrowserStore.getState().restoreConsoles(["c1"]);
    useDbBrowserStore.getState().openConsole("c1", "SELECT 1");
    useDbBrowserStore.getState().forgetConnection("c1");
    await vi.advanceTimersByTimeAsync(SAVE_DELAY_MS);
    expect(api.setSetting).not.toHaveBeenCalled();
    expect(consoles()).toEqual([]);
  });
});
