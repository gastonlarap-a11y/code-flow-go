import { beforeEach, describe, expect, it, vi } from "vitest";
import { useNavigationStore, type NavEntry } from "./navigationStore";
import { useUiStore } from "./uiStore";
import { useAgentsStore } from "./agentsStore";
import { goHistory } from "../lib/shortcuts";

// The stores reach Go through this module; nothing here should.
vi.mock("../lib/ipc/commands", () => ({
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
}));

const entry = (over: Partial<NavEntry>): NavEntry => ({
  view: "graph",
  projectId: null,
  settingsSection: null,
  agentsMode: null,
  ...over,
});

beforeEach(() => {
  useNavigationStore.setState({ history: [], index: -1, suppressPush: false, canGoBack: false, canGoForward: false });
  useUiStore.setState({ activeView: "graph", settingsOpen: false });
  useAgentsStore.setState({ mode: "consoles" });
});

describe("the back/forward history", () => {
  it("counts a Settings section and the agents view's mode as places", () => {
    const nav = useNavigationStore.getState();
    nav.push(entry({ view: "agents", agentsMode: "consoles" }));
    nav.push(entry({ view: "agents", agentsMode: "board" }));
    nav.push(entry({ view: "agents", agentsMode: "board", settingsSection: "general" }));
    nav.push(entry({ view: "agents", agentsMode: "board", settingsSection: "general" }));
    expect(useNavigationStore.getState().history).toHaveLength(3);
  });

  it("goes back to the consoles from the board, and forward to Settings over it", () => {
    const nav = useNavigationStore.getState();
    nav.push(entry({ view: "agents", agentsMode: "consoles" }));
    nav.push(entry({ view: "agents", agentsMode: "board" }));
    nav.push(entry({ view: "agents", agentsMode: "board", settingsSection: "general" }));
    useUiStore.setState({ activeView: "agents", settingsOpen: true, settingsSection: "general" });
    useAgentsStore.setState({ mode: "board" });

    goHistory("back");
    expect(useUiStore.getState().settingsOpen).toBe(false);
    expect(useAgentsStore.getState().mode).toBe("board");

    goHistory("back");
    expect(useAgentsStore.getState().mode).toBe("consoles");
    expect(useUiStore.getState().activeView).toBe("agents");

    goHistory("forward");
    goHistory("forward");
    expect(useUiStore.getState().settingsOpen).toBe(true);
    expect(useUiStore.getState().settingsSection).toBe("general");
  });
});
