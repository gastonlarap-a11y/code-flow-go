// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useRepoStore } from "../../state/repoStore";
import type { Project } from "../../types/domain";
import { NavigationSidebar } from "./NavigationSidebar";

const t = translate;

const project: Project = {
  id: "p1",
  workspace_id: "w1",
  name: "api-core",
  local_path: "/repos/api-core",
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

function openProject(open: boolean) {
  useWorkspaceStore.setState({
    activeWorkspaceId: "w1",
    activeProjectId: open ? "p1" : null,
    projectsByWorkspace: { w1: [project] },
  });
}

beforeEach(() => {
  useUiStore.setState({ activeView: "home" });
  useRepoStore.setState({ isGitRepo: true });
  // jsdom has no Popover API; the rail's tooltips call it.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("NavigationSidebar", () => {
  it("draws Code, Design and Tools, naming the project only where the contents follow it", () => {
    openProject(true);
    render(<NavigationSidebar />);

    const code = screen.getByRole("group", { name: new RegExp(t("nav.groupCode")) });
    const design = screen.getByRole("group", { name: new RegExp(t("nav.groupDesign")) });
    const tools = screen.getByRole("group", { name: new RegExp(t("nav.groupTools")) });

    expect(within(code).getByRole("button", { name: t("nav.module.graph") })).toBeTruthy();
    expect(within(design).getByRole("button", { name: t("nav.module.dbml") })).toBeTruthy();
    expect(within(tools).getByRole("button", { name: t("nav.module.dbconnections") })).toBeTruthy();

    // The followed project is part of the group's accessible name; the status bar shows it on screen.
    const follows = t("nav.groupFollows", { project: "api-core" });
    expect(code.getAttribute("aria-label")).toContain(follows);
    expect(design.getAttribute("aria-label")).toContain(follows);
    expect(tools.getAttribute("aria-label")).not.toContain("api-core");
  });

  it("shows a short word under every icon, and keeps the full name as the button's name", () => {
    openProject(true);
    render(<NavigationSidebar />);

    const workItems = screen.getByRole("button", { name: t("nav.module.workitems") });
    expect(within(workItems).getByText(t("nav.short.workitems"))).toBeTruthy();
    for (const button of screen.getAllByRole("button")) {
      expect(button.textContent?.trim()).not.toBe("");
    }
  });

  it("disables what follows a repository until one is open, and leaves Tools usable", () => {
    openProject(false);
    render(<NavigationSidebar />);

    const button = (key: Parameters<typeof t>[0]) =>
      screen.getByRole("button", { name: t(key) }) as HTMLButtonElement;
    expect(button("nav.module.editor").disabled).toBe(true);
    expect(button("nav.module.diagram").disabled).toBe(true);
    expect(button("nav.module.api").disabled).toBe(false);
    expect(button("nav.module.dbconnections").disabled).toBe(false);
  });

  it("opens the database connections from Tools", async () => {
    openProject(false);
    render(<NavigationSidebar />);

    await userEvent.click(screen.getByRole("button", { name: t("nav.module.dbconnections") }));
    expect(useUiStore.getState().activeView).toBe("dbconnections");
  });
});
