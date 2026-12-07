import { describe, expect, it } from "vitest";

import type { AgentTaskRefusal, AgentTaskRun } from "../../types/domain";
import { decidable, linesOf, refusalRows, refusedCount } from "./refusals";

const refusal = (tool: string, what: string, outside = false): AgentTaskRefusal => ({ tool, what, outside });

/** A turn by what it was refused: all the list reads of one. */
const turn = (...refused: AgentTaskRefusal[]): Pick<AgentTaskRun, "activity"> => ({ activity: { tools: [], reads: [], refused, undone: 0 } });

const docker = refusal("Bash", "docker ps | head -3");
const commit = refusal("Bash", 'cd . && git commit -m "wip"');

describe("what a turn was refused that is the person's to decide on (TASK-044)", () => {
  it("leaves out a commit and a push, which every turn is refused", () => {
    expect(decidable(turn(docker, commit, refusal("Bash", "git push origin HEAD")))).toEqual([docker]);
  });

  it("is nothing for a turn with no summary, and for no turn at all", () => {
    expect(decidable({ activity: null })).toEqual([]);
    expect(decidable(null)).toEqual([]);
    expect(refusedCount({ run: null })).toBe(0);
  });
});

describe("a task's refusals as one list", () => {
  it("says each thing once however many turns asked for it, the latest turn's first", () => {
    const install = refusal("Bash", "pnpm install --frozen-lockfile");
    const rows = refusalRows([turn(install, docker), turn(docker), turn(refusal("Bash", "orb start"), docker)], [], []);

    expect(rows.map((row) => [row.refusal.what, row.latest])).toEqual([
      ["orb start", true],
      ["docker ps | head -3", true],
      ["pnpm install --frozen-lockfile", false],
    ]);
    expect(rows.map((row) => row.lines)).toEqual([["orb start *"], ["docker ps *", "head *"], ["pnpm install *"]]);
  });

  it("reads one refused inside the sandbox and then outside it as the one that asked to leave", () => {
    const rows = refusalRows([turn(refusal("Bash", "docker ps", true)), turn(refusal("Bash", "docker ps"))], [], []);

    expect(rows).toHaveLength(1);
    expect(rows[0]?.refusal.outside).toBe(true);
  });

  it("keeps the latest turn's lines whatever their standing, and of earlier turns only what is still open", () => {
    const hosts = refusal("Edit", "/etc/hosts");
    const login = refusal("Bash", "az login");
    const rows = refusalRows(
      [turn(refusal("Bash", "go test ./..."), hosts, login, refusal("Bash", "go vet ./...")), turn(hosts, login, refusal("Bash", "go test ./pkg"))],
      ["Bash(go test *)"],
      ["az *"],
    );

    expect(rows.map((row) => [row.refusal.what, row.standing])).toEqual([
      ["/etc/hosts", "fixed"],
      ["az login", "kept"],
      ["go test ./pkg", "allowed"],
      ["go vet ./...", "open"],
    ]);
    // Only what a rule would allow, and none does yet, has lines to offer.
    expect(rows.map((row) => row.lines.length)).toEqual([0, 0, 0, 1]);
  });

  it("is empty for a task that was refused nothing, or only a commit", () => {
    expect(refusalRows([turn(), turn(commit)], [], [])).toEqual([]);
    expect(refusalRows([], [], [])).toEqual([]);
  });
});

describe("the rules a set of fields holds", () => {
  it("is each line once, in the order written, blanks left out", () => {
    expect(linesOf(["docker ps *\nhead *", "  head *  \n\npnpm install *"])).toEqual(["docker ps *", "head *", "pnpm install *"]);
    expect(linesOf([])).toEqual([]);
  });
});
