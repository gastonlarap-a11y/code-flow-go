import { describe, expect, it } from "vitest";
import type { AgentSession } from "../../state/agentsStore";
import type { TerminalStatus } from "../../types/domain";
import { consolesByProject, liveConsoles } from "./homeAgents";

// Only what these read; a console carries a dozen fields that say nothing here.
const session = (key: string, sessionId: string | null, projectId: string | null) =>
  ({ key, sessionId, projectId, title: key }) as AgentSession;
const status = (id: string, state: TerminalStatus["state"]) => ({ id, state }) as TerminalStatus;

describe("liveConsoles", () => {
  it("lists running consoles, the ones that want the person first, and leaves out stopped and exited ones", () => {
    const sessions = [
      session("a", "s-a", "p1"),
      session("b", "s-b", "p1"),
      session("c", null, "p1"),
      session("d", "s-d", "p2"),
      session("e", "s-e", null),
    ];
    const statuses = {
      "s-a": status("s-a", "running"),
      "s-b": status("s-b", "exited"),
      "s-d": status("s-d", "waiting_input"),
      // "s-e" has printed nothing yet: it is starting, which reads as running.
    };
    expect(liveConsoles(sessions, statuses).map((c) => c.session.key)).toEqual(["d", "a", "e"]);
  });
});

describe("consolesByProject", () => {
  it("counts each repository's consoles and those waiting, and none for a console in no repository", () => {
    const sessions = [session("a", "s-a", "p1"), session("b", "s-b", "p1"), session("e", "s-e", null)];
    const statuses = { "s-a": status("s-a", "attention"), "s-b": status("s-b", "running") };
    const counts = consolesByProject(liveConsoles(sessions, statuses));
    expect(counts.get("p1")).toEqual({ live: 2, waiting: 1 });
    expect(counts.size).toBe(1);
  });
});
