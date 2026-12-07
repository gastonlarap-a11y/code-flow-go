// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { WorkspaceAgent } from "../../types/domain";

// Only the module that reaches Go is mocked.
vi.mock("../../lib/bridge/host", () => ({
  invoke: vi.fn(),
  listen: vi.fn(() => Promise.resolve(() => undefined)),
  host: {},
}));

import { invoke } from "../../lib/bridge/host";
import { useAiProviderStore } from "../../state/aiProviderStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { SddSettings } from "./SddSettings";

const agent = (id: string, name: string, role: string, effort = ""): WorkspaceAgent => ({
  id, workspace_id: "w1", name, role, provider: "", model: "", effort, prompt: `You are the ${role}.`, enabled: true, sort_order: 0, created_at: "",
});
const mine = agent("a1", "Strict reviewer", "reviewer");
const roster = [mine, agent("a2", "Architect", "architect", "high"), agent("a3", "Developer", "developer", "medium")];

/** What Go holds: the workspace's agents, and what seeding them answers. */
let agents: WorkspaceAgent[];
let seed: () => Promise<WorkspaceAgent[]>;

const openAgents = async () => {
  render(<SddSettings />);
  fireEvent.click(screen.getByRole("tab", { name: "Agents" }));
  await screen.findByText("Strict reviewer");
};

beforeEach(() => {
  // jsdom has no Popover API, which the tooltips open through.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  agents = [mine];
  seed = () => {
    agents = roster;
    return Promise.resolve(roster);
  };
  vi.mocked(invoke).mockImplementation((method) => {
    switch (method) {
      case "list_workspace_agents":
        return Promise.resolve(agents);
      case "seed_workspace_agents":
        return seed();
      case "get_setting":
        return Promise.resolve(null);
      default:
        return Promise.resolve([]);
    }
  });
  // The cast: a workspace has more fields than the panel reads.
  useWorkspaceStore.setState({ activeWorkspaceId: "w1", workspaces: [{ id: "w1", name: "Work" }] as never });
  useAiProviderStore.setState({ providerId: "claude", taskProviders: {} });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

// TASK-036: an agent for each pipeline role the workspace has nobody for.
describe("the suggested roster", () => {
  it("adds the agents the workspace lacks, shows them, and says how many", async () => {
    await openAgents();
    fireEvent.click(screen.getByRole("button", { name: "Add suggested roster" }));

    await waitFor(() => expect(invoke).toHaveBeenCalledWith("seed_workspace_agents", { workspaceId: "w1" }));
    expect((await screen.findByRole("status")).textContent).toBe("2 agent(s) added.");
    expect(screen.getByText("Architect")).toBeTruthy();
    expect(screen.getByText("Developer")).toBeTruthy();
    expect(screen.getByText("Strict reviewer")).toBeTruthy();
    // What each was given is said on its row: the effort, with no model of its own.
    expect(screen.getByText("high")).toBeTruthy();
  });

  it("says that nothing was added when every role already has an agent", async () => {
    seed = () => Promise.resolve([mine]);
    await openAgents();
    fireEvent.click(screen.getByRole("button", { name: "Add suggested roster" }));
    expect((await screen.findByRole("status")).textContent).toBe("Every role already has an agent: nothing was added.");
  });

  it("says why when it could not, and leaves the agents as they were", async () => {
    seed = () => Promise.reject(new Error("database is locked"));
    await openAgents();
    fireEvent.click(screen.getByRole("button", { name: "Add suggested roster" }));
    expect((await screen.findByRole("alert")).textContent).toContain("database is locked");
    expect(screen.getByText("Strict reviewer")).toBeTruthy();
    expect(screen.queryByText("Architect")).toBeNull();
  });
});
