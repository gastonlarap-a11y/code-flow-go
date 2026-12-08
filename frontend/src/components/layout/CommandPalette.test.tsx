// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import type { Project } from "../../types/domain";
import { CommandPalette } from "./CommandPalette";

// The stores reach Go through this module; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  listRepoFiles: vi.fn(() => Promise.resolve([])),
}));

const t = translate;

function project(id: string, name: string): Project {
  return {
    id,
    workspace_id: "w1",
    name,
    local_path: `/repos/${name}`,
    remote_url: null,
    color: "#000",
    icon: "",
    ado_org: null,
    ado_project: null,
    ado_repo_id: null,
    github_owner: null,
    github_repo: null,
    github_host: null,
    sort_order: 0,
    created_at: "",
    fetch_on_open: null,
  };
}

function field(): HTMLInputElement {
  return screen.getByRole("textbox") as HTMLInputElement;
}

function activeRow(): string | null | undefined {
  return document.querySelector('[data-active="true"]')?.textContent;
}

beforeEach(() => {
  useUiStore.setState({ activeView: "home", paletteRecent: [] });
  useWorkspaceStore.setState({
    workspaces: [],
    activeWorkspaceId: "w1",
    activeProjectId: null,
    projectsByWorkspace: { w1: [project("p1", "api-core"), project("p2", "web-portal")] },
  });
});

afterEach(cleanup);

describe("CommandPalette", () => {
  it("moves the highlight with the arrows and opens the highlighted row, not the first", async () => {
    const onClose = vi.fn();
    render(<CommandPalette scope="commands" onClose={onClose} />);
    expect(activeRow()).toContain(t("home.title"));

    await userEvent.keyboard("{ArrowDown}");
    const second = activeRow();
    expect(second).not.toContain(t("home.title"));

    await userEvent.keyboard("{Enter}");
    expect(onClose).toHaveBeenCalled();
    expect(useUiStore.getState().activeView).not.toBe("home");
  });

  it("shows a view's shortcut at the end of its row", () => {
    render(<CommandPalette scope="commands" onClose={() => {}} />);
    const graph = screen.getByRole("button", { name: new RegExp(t("nav.module.graph")) });
    expect(graph.querySelector("kbd")).not.toBeNull();
  });

  it("swaps the scope from a chip and keeps what was typed", async () => {
    render(<CommandPalette onClose={() => {}} />);
    await userEvent.type(field(), "api");
    await userEvent.click(screen.getByRole("button", { name: `#${t("commandbar.scopeBranches")}` }));
    expect(field().value).toBe("#api");
    expect(
      screen.getByRole("button", { name: `#${t("commandbar.scopeBranches")}` }).getAttribute("aria-pressed"),
    ).toBe("true");

    await userEvent.click(screen.getByRole("button", { name: t("commandbar.scopeAll") }));
    expect(field().value).toBe("api");
  });

  it("lists what was just picked under Recent when the field is empty", async () => {
    const { unmount } = render(<CommandPalette onClose={() => {}} />);
    await userEvent.click(screen.getByRole("button", { name: "web-portal" }));
    unmount();

    render(<CommandPalette onClose={() => {}} />);
    expect(screen.getByText(t("commandbar.recent"))).toBeTruthy();
    // Listed once, under Recent, so the arrows never pass it twice.
    expect(screen.getAllByRole("button", { name: "web-portal" })).toHaveLength(1);
    expect(activeRow()).toContain("web-portal");

    await userEvent.type(field(), "web");
    expect(screen.queryByText(t("commandbar.recent"))).toBeNull();
  });
});
