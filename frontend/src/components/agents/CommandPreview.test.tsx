// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import type { AgentCommandPreview } from "../../types/domain";

vi.mock("../../lib/ipc/commands", () => ({ planAgentCommand: vi.fn() }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { CommandPreview } = await import("./CommandPreview");
const t = translate;

const preview = (over: Partial<AgentCommandPreview>): AgentCommandPreview => ({
  command: "agy --settings '/s.json'",
  servers: ["codemap", "docs"],
  skipped_servers: ["jira"],
  servers_blocked: "",
  instructions: false,
  instructions_skipped: false,
  skills: [],
  context_folders: [],
  protected_commands: [],
  protected_enforced: true,
  ...over,
});

afterEach(() => {
  cleanup();
});

describe("CommandPreview", () => {
  it("lists what an Antigravity console is handed, and what is left out", async () => {
    api.planAgentCommand.mockResolvedValueOnce(preview({}));
    render(<CommandPreview cwd="/w" command="agy" workspaceId="w1" withContext task="" />);

    expect(await screen.findByText(t("agents.previewServers", { list: "codemap, docs" }))).toBeTruthy();
    expect(screen.getByText(t("agents.previewSkippedServers", { list: "jira" }))).toBeTruthy();
  });

  // AGT-018: a folder of that name that is not CodeFlow's is left alone, and the console gets no server.
  it("says which folder kept the servers from being handed", async () => {
    api.planAgentCommand.mockResolvedValueOnce(
      preview({ servers: [], skipped_servers: ["codemap", "docs", "jira"], servers_blocked: ".agents/plugins/codeflow" }),
    );
    render(<CommandPreview cwd="/w" command="agy" workspaceId="w1" withContext task="" />);

    expect(await screen.findByText(t("agents.previewServersBlocked", { path: ".agents/plugins/codeflow" }))).toBeTruthy();
    expect(screen.queryByText(t("agents.previewSkippedServers", { list: "codemap, docs, jira" }))).toBeNull();
  });
});
