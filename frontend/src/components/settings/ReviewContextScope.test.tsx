// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { translate as t } from "../../state/languageStore";
import type { Project, ReviewContext } from "../../types/domain";
import { ReviewContextScope } from "./ReviewContextScope";

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  // jsdom lays nothing out; the Select scrolls its chosen option into view on opening.
  Element.prototype.scrollIntoView = () => {};
});

afterEach(() => {
  cleanup();
});

const project = (id: string, name: string): Project => ({
  id,
  workspace_id: "w",
  name,
  local_path: `/repos/${id}`,
  remote_url: null,
  color: "#03a447",
  icon: "git-branch",
  ado_org: null,
  ado_project: null,
  ado_repo_id: null,
  github_owner: null,
  github_repo: null,
  github_host: null,
  sort_order: 0,
  created_at: "",
  fetch_on_open: null,
});

const context = (project_id: string): ReviewContext => ({
  id: "c",
  workspace_id: "w",
  name: "Decisions",
  content: "",
  enabled: true,
  created_at: "",
  folder_id: "",
  patterns: "",
  project_id,
});

const projects = [project("a", "Alpha"), project("b", "Beta")];

/** The Select's own button: the one that opens a listbox. */
const trigger = () => {
  const found = screen.getAllByRole("button").find((button) => button.getAttribute("aria-haspopup") === "listbox");
  if (!found) throw new Error("no select on screen");
  return found;
};

// REVIEW-057: a review context can be one project's alone.
describe("ReviewContextScope", () => {
  it("says a context of the workspace is for every review, with no caveat", () => {
    render(<ReviewContextScope context={context("")} projects={projects} onChange={() => {}} />);

    expect(trigger().textContent).toContain(t("settings.contextScopeWorkspace"));
    expect(screen.queryByText(t("settings.contextScopeHint"))).toBeNull();
  });

  it("names the project a context is limited to, and says who is left out", () => {
    render(<ReviewContextScope context={context("b")} projects={projects} onChange={() => {}} />);

    expect(trigger().textContent).toContain(t("settings.contextScopeProject", { name: "Beta" }));
    expect(screen.getByText(t("settings.contextScopeHint"))).toBeTruthy();
  });

  it("answers with the project picked, and with nothing for the whole workspace", () => {
    const onChange = vi.fn();
    render(<ReviewContextScope context={context("b")} projects={projects} onChange={onChange} />);

    fireEvent.click(trigger());
    fireEvent.click(screen.getByRole("option", { name: t("settings.contextScopeProject", { name: "Alpha" }) }));
    expect(onChange).toHaveBeenLastCalledWith({ project_id: "a" });

    fireEvent.click(trigger());
    fireEvent.click(screen.getByRole("option", { name: t("settings.contextScopeWorkspace") }));
    expect(onChange).toHaveBeenLastCalledWith({ project_id: "" });
  });

  it("still shows a project that left the workspace, as one that is gone", () => {
    render(<ReviewContextScope context={context("moved")} projects={projects} onChange={() => {}} />);

    expect(trigger().textContent).toContain(t("settings.contextScopeGone"));
  });
});
