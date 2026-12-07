// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";

// Only the module that reaches Go is mocked.
vi.mock("../../lib/bridge/host", () => ({
  invoke: vi.fn(),
  listen: vi.fn(() => Promise.resolve(() => undefined)),
  host: {},
}));

import { invoke } from "../../lib/bridge/host";
import { AGENT_ALLOWED_KIND, linesLeftOut } from "../../lib/agents/allowed";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { WorkspacePromptEditor } from "./WorkspacePromptEditor";

/** The editor on the workspace's list of allowed rules, holding `stored`; answers what was saved. */
function openOn(stored: string) {
  const saved: unknown[] = [];
  vi.mocked(invoke).mockImplementation((command: string, params?: Record<string, unknown>) => {
    if (command === "get_workspace_prompt") return Promise.resolve(stored);
    if (command === "default_workspace_prompt") return Promise.resolve("");
    if (command === "set_workspace_prompt") saved.push(params?.content);
    return Promise.resolve(null);
  });
  render(
    <WorkspacePromptEditor
      kind={AGENT_ALLOWED_KIND}
      hintKey="settings.agentAllowedHint"
      placeholderKey="settings.agentAllowedPlaceholder"
      resetConfirmKey="settings.agentAllowedResetConfirm"
      leftOut={linesLeftOut}
    />,
  );
  return saved;
}

beforeEach(() => {
  useWorkspaceStore.setState({ activeWorkspaceId: "w1" });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

// TASK-040: the list is saved as the person wrote it, and the lines that are no rule are said.
describe("a workspace text read as a list", () => {
  it("says nothing of a list whose every line is a rule", async () => {
    openOn("# checks\ngo test *\nWebSearch");

    await screen.findByDisplayValue(/go test \*/);
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("names the lines that will not be used, as they are written", async () => {
    openOn("go test *");

    const field = await screen.findByDisplayValue("go test *");
    fireEvent.change(field, { target: { value: "go test *\nEdit\nBash(*)" } });

    const notice = screen.getByRole("status");
    expect(notice.textContent).toContain("Not used");
    expect([...notice.querySelectorAll("li")].map((line) => line.textContent)).toEqual(["Edit", "Bash(*)"]);
  });

  it("still saves the text as written: nothing the person typed is dropped", async () => {
    const saved = openOn("go test *");

    const field = await screen.findByDisplayValue("go test *");
    fireEvent.change(field, { target: { value: "go test *\nEdit" } });
    fireEvent.blur(field);

    await waitFor(() => expect(saved).toEqual(["go test *\nEdit"]));
  });
});
