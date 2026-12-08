// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useRepoStore } from "../../state/repoStore";
import type { Project, RepoStatusInfo } from "../../types/domain";
import { ModuleTabs } from "./ModuleTabs";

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

const tab = (key: Parameters<typeof t>[0]) => screen.queryByRole("button", { name: t(key) });

beforeEach(() => {
  useUiStore.setState({ activeView: "graph" });
  useRepoStore.setState({ isGitRepo: true, status: null });
  // jsdom has no Popover API; the tabs' tooltips call it.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("ModuleTabs", () => {
  it("draws the open repository's sections as Code and Design, each naming the repository it follows", () => {
    openProject(true);
    render(<ModuleTabs />);

    expect(screen.getByRole("navigation", { name: t("nav.projectSections", { project: "api-core" }) })).toBeTruthy();
    const code = screen.getByRole("group", { name: new RegExp(t("nav.groupCode")) });
    const design = screen.getByRole("group", { name: new RegExp(t("nav.groupDesign")) });
    expect(within(code).getByRole("button", { name: t("nav.module.graph") })).toBeTruthy();
    expect(within(code).getByRole("button", { name: t("nav.module.review") })).toBeTruthy();
    expect(within(design).getByRole("button", { name: t("nav.module.codemap") })).toBeTruthy();

    const follows = t("nav.groupFollows", { project: "api-core" });
    expect(code.getAttribute("aria-label")).toContain(follows);
    expect(design.getAttribute("aria-label")).toContain(follows);

    // The tools follow no repository and are the navigation column's.
    expect(tab("nav.module.agents")).toBeNull();
    expect(tab("nav.module.api")).toBeNull();
  });

  it("shows the short word in the tab and keeps the full name as the button's name", () => {
    openProject(true);
    render(<ModuleTabs />);

    const codemap = screen.getByRole("button", { name: t("nav.module.codemap") });
    expect(within(codemap).getByText(t("nav.short.codemap"))).toBeTruthy();
  });

  it("marks the tab that is on screen, and none while the view is not one of the repository's", () => {
    openProject(true);
    const { rerender } = render(<ModuleTabs />);
    expect(tab("nav.module.graph")?.getAttribute("aria-current")).toBe("page");

    useUiStore.setState({ activeView: "agents" });
    rerender(<ModuleTabs />);
    for (const button of screen.getAllByRole("button")) {
      expect(button.getAttribute("aria-current")).toBeNull();
    }
  });

  it("goes from another view to one of the repository's sections in one click", async () => {
    openProject(true);
    useUiStore.setState({ activeView: "agents" });
    render(<ModuleTabs />);

    await userEvent.click(screen.getByRole("button", { name: t("nav.module.editor") }));
    expect(useUiStore.getState().activeView).toBe("editor");
  });

  it("carries the uncommitted count on Changes, in the tab and in its name", () => {
    openProject(true);
    const status: RepoStatusInfo = {
      staged: [],
      unstaged: [
        { path: "a.go", status: "modified" },
        { path: "b.go", status: "modified" },
      ],
      untracked: [],
      conflicted: [],
      current_branch: "main",
      is_detached: false,
    };
    useRepoStore.setState({ status });
    render(<ModuleTabs />);

    const changes = screen.getByRole("button", {
      name: t("nav.moduleWithBadge", { module: t("nav.module.changes"), count: 2 }),
    });
    expect(within(changes).getByText("2")).toBeTruthy();
  });

  it("drops the history sections for a folder that is not a git repository", () => {
    openProject(true);
    useRepoStore.setState({ isGitRepo: false });
    render(<ModuleTabs />);

    expect(tab("nav.module.graph")).toBeNull();
    expect(tab("nav.module.changes")).toBeNull();
    expect(tab("nav.module.review")).toBeNull();
    expect(tab("nav.module.editor")).not.toBeNull();
    expect(tab("nav.module.diagram")).not.toBeNull();
  });

  it("draws nothing with no repository open", () => {
    openProject(false);
    const { container } = render(<ModuleTabs />);
    expect(container.firstChild).toBeNull();
  });

  it("starts with the open repository's name, which lists the others", async () => {
    openProject(true);
    useUiStore.setState({ commandPaletteOpen: false });
    render(<ModuleTabs />);
    await userEvent.click(screen.getByRole("button", { name: t("nav.switchProject", { project: "api-core" }) }));
    expect(useUiStore.getState().commandPaletteOpen).toBe(true);
    expect(useUiStore.getState().commandPaletteScope).toBe("projects");
  });
});
