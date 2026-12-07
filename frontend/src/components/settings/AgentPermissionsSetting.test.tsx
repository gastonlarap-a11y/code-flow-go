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
import { translate as t } from "../../state/languageStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { AgentPermissionsSetting } from "./AgentPermissionsSetting";

/** The Select's own button: the one that opens a listbox. */
const trigger = () => {
  const found = screen.getAllByRole("button").find((button) => button.getAttribute("aria-haspopup") === "listbox");
  if (!found) throw new Error("no select on screen");
  return found;
};

/** The setting on a workspace whose stored choice is `stored`; answers what was saved. */
function show(stored: string, failing = false) {
  const saved: { workspaceId: unknown; kind: unknown; content: unknown }[] = [];
  vi.mocked(invoke).mockImplementation((command: string, params?: Record<string, unknown>) => {
    if (command === "get_workspace_prompt") return Promise.resolve(stored);
    if (command === "set_workspace_prompt") {
      if (failing) return Promise.reject(new Error("the store is closed"));
      saved.push({ workspaceId: params?.workspaceId, kind: params?.kind, content: params?.content });
    }
    return Promise.resolve(null);
  });
  render(<AgentPermissionsSetting />);
  return saved;
}

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  // jsdom lays nothing out; the Select scrolls its chosen option into view on opening.
  Element.prototype.scrollIntoView = () => {};
  useWorkspaceStore.setState({ activeWorkspaceId: "w1" });
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

// TASK-044: how a workspace's agents are held in a background turn.
describe("AgentPermissionsSetting", () => {
  it("is automatic for a workspace that never chose, and says what that means", async () => {
    show("");

    await waitFor(() => expect(trigger().textContent).toContain(t("settings.agentPermissionsAuto")));
    expect(screen.getByText(t("settings.agentPermissionsAutoHint"))).toBeTruthy();
  });

  it("shows the stricter choice where the workspace made it", async () => {
    show("rules");

    await waitFor(() => expect(trigger().textContent).toContain(t("settings.agentPermissionsRules")));
    expect(screen.getByText(t("settings.agentPermissionsRulesHint"))).toBeTruthy();
  });

  it("saves the choice for the workspace, as the word Go reads", async () => {
    const saved = show("");
    await waitFor(() => expect(trigger().textContent).toContain(t("settings.agentPermissionsAuto")));

    fireEvent.click(trigger());
    fireEvent.click(screen.getByRole("option", { name: t("settings.agentPermissionsRules") }));

    await waitFor(() => expect(saved).toEqual([{ workspaceId: "w1", kind: "agent_permissions", content: "rules" }]));
    expect(trigger().textContent).toContain(t("settings.agentPermissionsRules"));
  });

  it("goes back to what was stored when the choice could not be saved", async () => {
    show("", true);
    await waitFor(() => expect(trigger().textContent).toContain(t("settings.agentPermissionsAuto")));

    fireEvent.click(trigger());
    fireEvent.click(screen.getByRole("option", { name: t("settings.agentPermissionsRules") }));

    await waitFor(() => expect(trigger().textContent).toContain(t("settings.agentPermissionsAuto")));
  });
});
