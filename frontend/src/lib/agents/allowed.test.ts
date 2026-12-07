import { describe, expect, it } from "vitest";

// Raw text through Vite, as the other cross-language test reads its file: the renderer has no Node
// types.
import shared from "../../../../backend/shared/protected/testdata/allowed.json?raw";

import { parseAllowed, ruleFor, withAllowed } from "./allowed";

interface SharedCase {
  name: string;
  text: string;
  rules: string[];
  ignored: string[];
}

/**
 * The TypeScript half of TASK-040's list. Go decides what a turn is started on; this decides what
 * Settings tells the person about their own lines. Both read the same cases — the Go half is
 * `backend/shared/protected/allowed_test.go`.
 */
describe("parseAllowed reads the list as Go reads it", () => {
  // The file's shape is this repository's own; a wrong one fails the assertions below.
  const { cases } = JSON.parse(shared) as { cases: SharedCase[] };

  it("has cases to be held to", () => {
    expect(cases.length).toBeGreaterThan(5);
  });

  it.each(cases.map((c) => [c.name, c] as const))("%s", (_name, c) => {
    expect(parseAllowed(c.text)).toEqual({ rules: c.rules, ignored: c.ignored });
  });

  it("keeps no more rules than Go does, and says the line that is too long", () => {
    const many = Array.from({ length: 100 }, (_, i) => `make target-${i}`).join("\n");
    const list = parseAllowed(`${"z".repeat(201)}\n${many}`);
    expect(list.rules).toHaveLength(64);
    expect(list.rules[0]).toBe("Bash(make target-0)");
    expect(list.ignored).toEqual(["z".repeat(201)]);
  });
});

describe("ruleFor offers the line that would allow what was refused", () => {
  it.each([
    ["a command by its first words", { tool: "Bash", what: "go test ./..." }, "go test *"],
    ["a command with flags by its name alone", { tool: "Bash", what: "ls -la src" }, "ls *"],
    ["a command with a path by its name alone", { tool: "Bash", what: "cat ./go.mod" }, "cat *"],
    ["a bare command", { tool: "Bash", what: "make" }, "make *"],
    ["a script with its task", { tool: "Bash", what: "./gradlew build --offline" }, "./gradlew build *"],
    ["the first of several chained", { tool: "Bash", what: "pnpm test && pnpm lint" }, "pnpm test *"],
    ["the first of a pipe", { tool: "Bash", what: "go env GOARCH | tr a-z A-Z" }, "go env *"],
    ["a site by its host", { tool: "WebFetch", what: "https://pkg.go.dev/net/http?tab=doc" }, "WebFetch(domain:pkg.go.dev)"],
    ["a search", { tool: "WebSearch", what: "go 1.27 release notes" }, "WebSearch"],
  ])("%s", (_name, refusal, line) => {
    expect(ruleFor(refusal)).toBe(line);
    expect(parseAllowed(line).ignored, "what is offered is a rule the list takes").toEqual([]);
  });

  it.each([
    ["a file it may not write", { tool: "Edit", what: "/etc/hosts" }],
    ["an MCP tool", { tool: "mcp__tickets__create", what: "" }],
    ["an address that is none", { tool: "WebFetch", what: "not a url" }],
    ["a host with no name to allow", { tool: "WebFetch", what: "http://localhost:3000/" }],
    ["a command that is a substitution", { tool: "Bash", what: "$(cat x) y" }],
    ["nothing", { tool: "Bash", what: "   " }],
  ])("offers nothing for %s", (_name, refusal) => {
    expect(ruleFor(refusal)).toBe("");
  });
});

describe("withAllowed adds one rule to the stored list", () => {
  it("starts a list", () => {
    expect(withAllowed("", "go test *")).toBe("go test *");
  });

  it("adds at the end and keeps what the person wrote, comments included", () => {
    expect(withAllowed("# checks\ngo vet *\n", "  go test *  ")).toBe("# checks\ngo vet *\ngo test *");
  });

  it("leaves a list that already holds the rule as it is, however it was written", () => {
    const stored = "Bash(go  test *)\nWebSearch";
    expect(withAllowed(stored, "go test *")).toBe(stored);
    expect(withAllowed(stored, "websearch")).toBe(stored);
  });

  it.each([["a whole tool", "Bash"], ["nothing", "   "], ["a comment", "# go test *"], ["two rules", "go test *\ngo vet *"], ["a rule and a line that is none", "go test *\nEdit"]])(
    "refuses %s",
    (_name, line) => {
      expect(withAllowed("go vet *", line)).toBeNull();
    },
  );
});
