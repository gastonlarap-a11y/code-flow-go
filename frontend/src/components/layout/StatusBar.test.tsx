// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import type { Project, Workspace } from "../../types/domain";

// The one module that reaches Go; nothing here should. The usage pill polls it on mount.
// The usage pill asks for its measurements and for which window it shows; neither answers here.
vi.mock("../../lib/ipc/commands", () => ({
  usageSnapshot: vi.fn(() => new Promise(() => {})),
  getSetting: vi.fn(() => new Promise(() => {})),
  // Folding the side column is kept across runs (UX-REDESIGN IV.14).
  setSetting: vi.fn(() => Promise.resolve()),
}));

const { useWorkspaceStore } = await import("../../state/workspaceStore");
const { useRepoStore } = await import("../../state/repoStore");
const { useUiStore } = await import("../../state/uiStore");
const { StatusBar } = await import("./StatusBar");
const { CommandHeader } = await import("./CommandHeader");

const t = translate;

// Only the fields the pills read.
const workspace = { id: "w1", name: "Acme", color: "#123456" } as Workspace;
const project = { id: "p1", workspace_id: "w1", name: "api-core", local_path: "/repos/api-core", color: "#000" } as Project;

beforeEach(() => {
  useWorkspaceStore.setState({
    workspaces: [workspace],
    activeWorkspaceId: "w1",
    activeProjectId: "p1",
    projectsByWorkspace: { w1: [project] },
  });
  useRepoStore.setState({ isGitRepo: true, status: null, branches: [] });
  // jsdom has no Popover API; the tooltips call it.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("StatusBar", () => {
  it("is a landmark holding the context, the actions and the panel toggles", () => {
    render(<StatusBar />);
    const bar = screen.getByRole("contentinfo", { name: t("statusbar.title") });

    expect(within(bar).getByText("Acme")).toBeTruthy();
    expect(within(bar).getByText("api-core")).toBeTruthy();
    for (const label of ["titlebar.goBack", "statusbar.aiPanel", "terminal.toggle", "statusbar.settings"] as const) {
      expect(within(bar).getByRole("button", { name: t(label) })).toBeTruthy();
    }
  });

  it("opens its menus upward, since there is no room below the bottom of the window", () => {
    render(<StatusBar />);

    fireEvent.click(screen.getByRole("button", { name: t("titlebar.aiActions") }));
    const chat = screen.getByRole("button", { name: t("titlebar.openChat") });
    expect(chat.parentElement?.className).toContain("bottom-full");

    const workspaceTrigger = screen.getByRole("button", { name: /Acme/ });
    fireEvent.click(workspaceTrigger);
    expect(workspaceTrigger.nextElementSibling?.className).toContain("bottom-full");
  });

  it("closes the AI actions menu on Escape", () => {
    render(<StatusBar />);
    fireEvent.click(screen.getByRole("button", { name: t("titlebar.aiActions") }));
    expect(screen.queryByRole("button", { name: t("titlebar.openChat") })).toBeTruthy();

    fireEvent.keyDown(window, { key: "Escape" });

    expect(screen.queryByRole("button", { name: t("titlebar.openChat") })).toBeNull();
  });

  it("toggles the context panel only in a view that has one", () => {
    useUiStore.setState({ activeView: "changes", contextPanelOpen: true });
    const { rerender } = render(<StatusBar />);
    const toggle = screen.getByRole("button", { name: t("nav.contextPanel") });
    expect(toggle.getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(toggle);
    expect(useUiStore.getState().contextPanelOpen).toBe(false);

    useUiStore.setState({ activeView: "agents", contextPanelOpen: false });
    rerender(<StatusBar />);
    const none = screen.getByRole("button", { name: t("nav.contextPanelNone") });
    expect(none.getAttribute("aria-disabled")).toBe("true");
    expect(none.getAttribute("aria-pressed")).toBeNull();
    fireEvent.click(none);
    expect(useUiStore.getState().contextPanelOpen).toBe(false);
  });
});

describe("CommandHeader", () => {
  it("keeps only search at the top", () => {
    render(<CommandHeader />);
    const header = screen.getByRole("banner");

    // Window caption buttons exist only on Windows, and jsdom reports no platform.
    const names = within(header)
      .getAllByRole("button")
      .map((button) => button.getAttribute("aria-label"))
      .filter((name) => name !== t("titlebar.minimize") && name !== t("titlebar.maximize") && name !== t("titlebar.closeWindow"));
    expect(names).toEqual([t("commandbar.label")]);
  });
});
