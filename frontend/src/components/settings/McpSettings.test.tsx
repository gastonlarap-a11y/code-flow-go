// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { WorkspaceMcp } from "../../types/domain";

// Only the module that reaches Go is mocked.
vi.mock("../../lib/bridge/host", () => ({
  invoke: vi.fn(),
  listen: vi.fn(() => Promise.resolve(() => undefined)),
  host: {},
}));

import { invoke } from "../../lib/bridge/host";
import { useAiProviderStore } from "../../state/aiProviderStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { McpSettings } from "./McpSettings";

const server = (id: string, name: string, enabled = true): WorkspaceMcp => ({
  id, workspace_id: "w1", name, command: "run-it", args: "", env: "", enabled, created_at: "",
});

const NOT_HANDED = /Background turns are not handed this server/;

/** Renders the panel over what Go holds and opens one server's row. */
const openRow = async (servers: WorkspaceMcp[], name: string) => {
  vi.mocked(invoke).mockImplementation((method) =>
    Promise.resolve(method === "list_workspace_mcps" ? servers : null),
  );
  render(<McpSettings />);
  fireEvent.click(await screen.findByText(name));
};

beforeEach(() => {
  // jsdom has no Popover API, which the tooltips open through.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  // The cast: a workspace has more fields than the panel reads.
  useWorkspaceStore.setState({ activeWorkspaceId: "w1", workspaces: [{ id: "w1", name: "Work" }] as never });
  useAiProviderStore.setState({ providerId: "claude", taskProviders: {} });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

// TASK-037: a workspace's servers reach its background turns, which call them without asking.
describe("the workspace's MCP servers and its background turns", () => {
  it("says, where a server is switched on, that a turn nobody watches will use it", async () => {
    await openRow([server("m1", "tickets")], "tickets");

    expect(screen.getByText(/A background turn calls a server without asking/)).toBeTruthy();
    expect(screen.getByText(/Turns that only read .* get the code map alone/)).toBeTruthy();
  });

  it("says so on a server whose name a background turn cannot be handed", async () => {
    await openRow([server("m1", "my server, v2")], "my server, v2");

    expect(screen.getByText(NOT_HANDED)).toBeTruthy();
  });

  it("says nothing of the name when it can be handed", async () => {
    await openRow([server("m1", "tickets-v2_prod")], "tickets-v2_prod");

    expect(screen.queryByText(NOT_HANDED)).toBeNull();
  });

  it("nor of a server switched off, which no agent gets", async () => {
    await openRow([server("m1", "my server, v2", false)], "my server, v2");

    expect(screen.queryByText(NOT_HANDED)).toBeNull();
  });
});
