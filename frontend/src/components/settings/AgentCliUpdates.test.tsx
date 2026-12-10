// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import { useAgentCliStore } from "../../state/agentCliStore";
import type { AgentCliStatus } from "../../types/domain";
import { AgentCliUpdates } from "./AgentCliUpdates";

const t = translate;

const cli = (id: string, others: string[]): AgentCliStatus => ({
  id,
  name: id,
  installed: true,
  path: `/opt/homebrew/bin/${id}`,
  method: "npm",
  version: "2.1.341",
  latest: "2.1.341",
  outdated: false,
  self_updating: false,
  can_update: true,
  other_installs: others,
});

beforeEach(() => {
  // The panel looks on mount; here what it shows is what the store already holds.
  useAgentCliStore.setState({ check: vi.fn(() => Promise.resolve()), checking: false, updating: null });
});

afterEach(() => {
  cleanup();
});

describe("AgentCliUpdates", () => {
  it("says when a CLI is installed twice, naming both (CLI-007)", () => {
    const other = "/Users/me/.local/share/mise/installs/node/24/bin/claude";
    useAgentCliStore.setState({ statuses: [cli("claude", [other]), cli("codex", [])] });

    render(<AgentCliUpdates />);

    const notes = screen.getAllByRole("note");
    expect(notes).toHaveLength(1);
    expect(notes[0]!.textContent).toBe(t("agentCli.otherInstalls", { path: "/opt/homebrew/bin/claude", others: other }));
  });

  it("says nothing of it for a CLI installed once", () => {
    useAgentCliStore.setState({ statuses: [cli("claude", [])] });

    render(<AgentCliUpdates />);

    expect(screen.queryByRole("note")).toBeNull();
  });
});
