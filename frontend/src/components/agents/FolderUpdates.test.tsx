// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { draftTask } from "../../lib/agents/tasks";
import { useAgentsStore } from "../../state/agentsStore";
import { translate } from "../../state/languageStore";
import { FolderUpdates } from "./FolderUpdates";
import type { AgentFolderUpdate, AgentTask } from "../../types/domain";

const t = translate;

const file = (path: string, added: number, removed = 0) => ({ path, added, removed });

const taskWith = (updated: AgentFolderUpdate[] | undefined): AgentTask => ({
  ...draftTask("w1", "p1"),
  id: "t1",
  title: "Export CSV",
  status: "review",
  pipeline: "own",
  progress: {
    step: "record",
    step_index: 2,
    steps: 2,
    asks: 0,
    questions: [],
    review: null,
    awaiting: "",
    approve_plan: false,
    provider: "",
    model: "",
    effort: "",
    attempt: 1,
    dispatches: 2,
    state: "done",
    note: "",
    resume_at: null,
    // A state stored before context steps existed has no list at all.
    updated: updated as AgentFolderUpdate[], // the wire can still say less than the type
  },
});

const openInFolder = vi.fn();

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  openInFolder.mockClear();
  useAgentsStore.setState({ openInFolder });
});

afterEach(() => {
  cleanup();
});

describe("FolderUpdates", () => {
  it("shows nothing for a task whose pipeline updated no folder", () => {
    const { container } = render(<FolderUpdates task={taskWith([])} />);
    expect(container.firstChild).toBeNull();

    cleanup();
    const old = render(<FolderUpdates task={taskWith(undefined)} />);
    expect(old.container.firstChild).toBeNull();
  });

  it("lists what a step left uncommitted in its folder, and counts what it does not name", () => {
    const files = [file("decisions/ADR-007.md", 24), file("index.md", 1, 1), file("a.md", 1), file("b.md", 1), file("c.md", 1), file("d.md", 1)];
    render(<FolderUpdates task={taskWith([{ step: "record", folder: "/work/docs", files, summary: "Wrote ADR-007." }])} />);

    expect(screen.getByText(t("tasks.folderUpdate.changed", { folder: "docs", count: 6 }))).toBeTruthy();
    expect(screen.getByText("decisions/ADR-007.md")).toBeTruthy();
    expect(screen.getByText("+24 −0")).toBeTruthy();
    expect(screen.queryByText("c.md")).toBeNull();
    expect(screen.getByText(t("tasks.folderUpdate.more", { count: 2 }))).toBeTruthy();
  });

  it("says when a step changed nothing", () => {
    render(<FolderUpdates task={taskWith([{ step: "record", folder: "/work/docs", files: [], summary: "" }])} />);
    expect(screen.getByText(t("tasks.folderUpdate.none", { folder: "docs" }))).toBeTruthy();
  });

  it("opens a console in the folder, asked to show the changes and commit nothing", () => {
    render(<FolderUpdates task={taskWith([{ step: "record", folder: "/work/docs", files: [file("index.md", 1)], summary: "" }])} />);

    fireEvent.click(screen.getByRole("button", { name: t("tasks.folderUpdate.open") }));

    expect(openInFolder).toHaveBeenCalledWith("/work/docs", t("tasks.folderUpdate.reviewTask", { title: "Export CSV" }));
  });
});
