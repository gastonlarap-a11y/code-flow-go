// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createPullRequest, listBranches } from "../../lib/ipc/commands";
import { translate } from "../../state/languageStore";
import { CreatePrModal } from "./CreatePrModal";
import type { BranchInfo, Project, PullRequestSummary } from "../../types/domain";

// The modal and the store behind it reach Go through this module; every call is a stub.
vi.mock("../../lib/ipc/commands", () => ({
  listBranches: vi.fn(),
  generatePrDescription: vi.fn(),
  createPullRequest: vi.fn(),
  listPullRequests: vi.fn(() => Promise.resolve([])),
}));

// Only what the modal reads of each; the casts stand in for the rest of the two shapes.
const project = { id: "p1", local_path: "/repo" } as Project;
const branch = (name: string, isHead = false) => ({ name, is_remote: false, is_head: isHead }) as BranchInfo;

const create = vi.mocked(createPullRequest);

beforeEach(() => {
  // jsdom has no Popover API, which the modal's own controls reach for.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  vi.mocked(listBranches).mockResolvedValue([branch("main"), branch("feature/mine", true), branch("agent/task")]);
  create.mockReset();
  create.mockResolvedValue({ id: 7, title: "The work", url: "https://example.test/pr/7" } as PullRequestSummary);
});
afterEach(cleanup);

const submit = async (title: string) => {
  fireEvent.change(await screen.findByPlaceholderText(translate("createPr.titlePlaceholder")), { target: { value: title } });
  // The branches have arrived once the source is named; until then the form cannot be sent.
  await waitFor(() => expect(screen.getByRole<HTMLButtonElement>("button", { name: translate("createPr.create") }).disabled).toBe(false));
  fireEvent.click(screen.getByRole("button", { name: translate("createPr.create") }));
};

describe("CreatePrModal", () => {
  // AGT-026: the agent's branch has usually never been pushed.
  it("hands over an agent's work as a draft, pushing its branch first", async () => {
    const order: string[] = [];
    const push = vi.fn(() => {
      order.push("push");
      return Promise.resolve();
    });
    create.mockImplementation((...args) => {
      order.push("create");
      return Promise.resolve({ id: 7, title: args[1], url: "" } as PullRequestSummary);
    });
    const onCreated = vi.fn();
    render(<CreatePrModal project={project} delivery={{ source: "agent/task", target: "main", push }} onClose={vi.fn()} onCreated={onCreated} />);

    expect(await screen.findByText(translate("createPr.pushesFirst", { branch: "agent/task" }))).toBeTruthy();
    await submit("The work");

    await waitFor(() => expect(onCreated).toHaveBeenCalledOnce());
    expect(order).toEqual(["push", "create"]);
    expect(create).toHaveBeenCalledExactlyOnceWith("p1", "The work", "", "agent/task", "main", true);
  });

  it("opens no pull request when the push fails", async () => {
    const push = vi.fn(() => Promise.reject(new Error("no remote named origin")));
    const onCreated = vi.fn();
    render(<CreatePrModal project={project} delivery={{ source: "agent/task", target: "main", push }} onClose={vi.fn()} onCreated={onCreated} />);

    await submit("The work");

    await waitFor(() => expect(push).toHaveBeenCalledOnce());
    expect(create).not.toHaveBeenCalled();
    expect(onCreated).not.toHaveBeenCalled();
  });

  it("without a delivery starts from the checked-out branch, pushes nothing and is not a draft", async () => {
    render(<CreatePrModal project={project} onClose={vi.fn()} onCreated={vi.fn()} />);

    await submit("Mine");

    await waitFor(() => expect(create).toHaveBeenCalledExactlyOnceWith("p1", "Mine", "", "feature/mine", "main", false));
    expect(screen.queryByText(/origin/)).toBeNull();
  });
});
