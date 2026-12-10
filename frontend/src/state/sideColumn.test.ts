import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../lib/ipc/commands", () => ({
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
}));

const api = vi.mocked(await import("../lib/ipc/commands"));
const { SIDE_OPEN_KEY, useUiStore } = await import("./uiStore");
const { useLayoutStore } = await import("./layoutStore");

// UX-REDESIGN IV.14: the view's side column, folded or not, is kept across runs.
describe("the side column's fold", () => {
  beforeEach(() => {
    api.setSetting.mockClear();
    api.getSetting.mockReset();
    api.getSetting.mockResolvedValue(null);
    useUiStore.setState({ contextPanelOpen: true });
  });

  it("is written when toggled", () => {
    useUiStore.getState().toggleContextPanel();
    expect(useUiStore.getState().contextPanelOpen).toBe(false);
    expect(api.setSetting).toHaveBeenCalledWith(SIDE_OPEN_KEY, "false");
  });

  it("is read back with the layout, open unless it was folded", async () => {
    api.getSetting.mockImplementation((key: string) => Promise.resolve(key === SIDE_OPEN_KEY ? "false" : null));
    await useLayoutStore.getState().init();
    expect(useUiStore.getState().contextPanelOpen).toBe(false);

    api.getSetting.mockResolvedValue(null);
    await useLayoutStore.getState().init();
    expect(useUiStore.getState().contextPanelOpen).toBe(true);
  });
});
