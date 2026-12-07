import { describe, expect, it } from "vitest";

// Raw text through Vite, as the other cross-language test reads its file: the renderer has no Node
// types.
import shared from "../../../../backend/shared/protected/testdata/allowed.json?raw";

import { covers, isKept, parseAllowed, parsePermissions, protectedPatterns, rulesFor, standingOf, withAllowed, withAllowedLines } from "./allowed";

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

describe("rulesFor offers the lines that would allow what was refused", () => {
  it.each([
    ["a command by its first words", { tool: "Bash", what: "go test ./..." }, ["go test *"]],
    ["a command with flags by its name alone", { tool: "Bash", what: "ls -la src" }, ["ls *"]],
    ["a command with a path by its name alone", { tool: "Bash", what: "cat ./go.mod" }, ["cat *"]],
    ["a bare command", { tool: "Bash", what: "make" }, ["make *"]],
    ["a script with its task", { tool: "Bash", what: "./gradlew build --offline" }, ["./gradlew build *"]],
    ["each of several chained", { tool: "Bash", what: "pnpm test && pnpm lint" }, ["pnpm test *", "pnpm lint *"]],
    // TASK-044, measured: `docker ps *` alone left `docker ps | head` refused.
    ["each side of a pipe", { tool: "Bash", what: "docker ps --format '{{.Names}}' 2>&1 | head -5" }, ["docker ps *", "head *"]],
    ["a command said twice in a line, once", { tool: "Bash", what: "ls -a src; ls -l lib || ls ./tmp" }, ["ls *"]],
    [
      "the commands of a line, past what is no command's name",
      { tool: "Bash", what: 'D="$TMPDIR/x" && rm -rf "$D"; f=$(ls | head -1)\nsed -n 1,5p "$f"' },
      ["rm *", "head *", "sed *"],
    ],
    ["a site by its host", { tool: "WebFetch", what: "https://pkg.go.dev/net/http?tab=doc" }, ["WebFetch(domain:pkg.go.dev)"]],
    ["a search", { tool: "WebSearch", what: "go 1.27 release notes" }, ["WebSearch"]],
  ])("%s", (_name, refusal, lines) => {
    expect(rulesFor(refusal)).toEqual(lines);
    expect(parseAllowed(lines.join("\n")).ignored, "what is offered are rules the list takes").toEqual([]);
    expect(covers(parseAllowed(lines.join("\n")).rules, refusal), "and with them the refusal is allowed").toBe(true);
  });

  it.each([
    ["a file it may not write", { tool: "Edit", what: "/etc/hosts" }],
    ["an MCP tool", { tool: "mcp__tickets__create", what: "" }],
    ["an address that is none", { tool: "WebFetch", what: "not a url" }],
    ["a host with no name to allow", { tool: "WebFetch", what: "http://localhost:3000/" }],
    ["a command that is a substitution", { tool: "Bash", what: "$(cat x) y" }],
    ["nothing", { tool: "Bash", what: "   " }],
  ])("offers nothing for %s", (_name, refusal) => {
    expect(rulesFor(refusal)).toEqual([]);
    expect(standingOf(refusal, ["Bash(cat *)", "WebFetch(domain:go.dev)"], [])).toBe("fixed");
  });
});

describe("covers says whether the workspace's rules already allow what was refused", () => {
  const piped = { tool: "Bash", what: "docker ps --format x | head -5" };

  it.each([
    ["one side of a pipe is not the line", ["Bash(docker ps *)"], piped, false],
    ["both sides are", ["Bash(docker ps *)", "Bash(head *)"], piped, true],
    ["a wider rule holds a narrower command", ["Bash(docker *)", "Bash(head *)"], piped, true],
    ["a rule holds its command with nothing after it", ["Bash(make *)"], { tool: "Bash", what: "make" }, true],
    ["but not another command that starts the same", ["Bash(make *)"], { tool: "Bash", what: "makepkg -s" }, false],
    ["the older spelling of a prefix", ["Bash(docker ps:*)"], { tool: "Bash", what: "docker ps -a" }, true],
    ["a wildcard in the middle", ["Bash(pnpm * --filter web)"], { tool: "Bash", what: "pnpm test --filter web" }, true],
    ["a command spelled out", ["Bash(go vet ./...)"], { tool: "Bash", what: "go  vet   ./..." }, true],
    ["nothing allowed", [], piped, false],
    ["any search", ["WebSearch"], { tool: "WebSearch", what: "go 1.27" }, true],
    ["a site by its host", ["WebFetch(domain:pkg.go.dev)"], { tool: "WebFetch", what: "https://pkg.go.dev/net/http" }, true],
    ["another site", ["WebFetch(domain:pkg.go.dev)"], { tool: "WebFetch", what: "https://go.dev/doc" }, false],
    ["a site under a wildcard", ["WebFetch(domain:*.go.dev)"], { tool: "WebFetch", what: "https://pkg.go.dev/net/http" }, true],
    ["the whole web", ["WebFetch"], { tool: "WebFetch", what: "https://go.dev/doc" }, true],
    ["a file is nobody's rule to allow", ["Bash(cat *)"], { tool: "Edit", what: "/etc/hosts" }, false],
  ])("%s", (_name, rules, refusal, allowed) => {
    expect(covers(rules, refusal)).toBe(allowed);
  });
});

describe("what is kept to the person is never a rule's to allow", () => {
  it.each([
    ["a protected command", ["az *"], { tool: "Bash", what: "az account show" }, true],
    ["one inside a line that chains several", ["terraform apply *"], { tool: "Bash", what: "cd infra && terraform apply -auto-approve" }, true],
    ["a pattern with a wildcard inside", ["pnpm *iris:init:dev*"], { tool: "Bash", what: "pnpm run iris:init:dev --force" }, true],
    ["a commit, whatever the workspace protects", [], { tool: "Bash", what: 'git add . && git commit -m "x"' }, true],
    ["a push", [], { tool: "Bash", what: "git push origin HEAD" }, true],
    ["git with another verb", [], { tool: "Bash", what: "git fetch origin" }, false],
    ["another command", ["az *"], { tool: "Bash", what: "azcopy sync a b" }, false],
    ["a page is no command", ["az *"], { tool: "WebFetch", what: "az *" }, false],
  ])("%s", (_name, patterns, refusal, kept) => {
    expect(isKept(patterns, refusal)).toBe(kept);
    // Protected wins over a rule that would allow it, as it does in the engine.
    if (kept) expect(standingOf(refusal, ["Bash(az *)", "Bash(git *)", "Bash(terraform *)", "Bash(cd *)", "Bash(pnpm *)"], patterns)).toBe("kept");
  });

  it("reads the protected list as Go does", () => {
    expect(protectedPatterns("# deploys\n  terraform   apply *  \naz *\naz  *\n*\n* *\necho $(az login)\n")).toEqual(["terraform apply *", "az *"]);
  });

  it("tells the four standings of a refusal apart", () => {
    const rules = ["Bash(go test *)"];
    expect(standingOf({ tool: "Bash", what: "go test ./..." }, rules, [])).toBe("allowed");
    expect(standingOf({ tool: "Bash", what: "go vet ./..." }, rules, [])).toBe("open");
    expect(standingOf({ tool: "Bash", what: "az login" }, rules, ["az *"])).toBe("kept");
    expect(standingOf({ tool: "Edit", what: "/etc/hosts" }, rules, [])).toBe("fixed");
  });
});

describe("how the workspace holds its agents is read as Go reads it", () => {
  it.each([["", "auto"], [null, "auto"], [undefined, "auto"], ["auto", "auto"], ["rules", "rules"], ["  Rules\n", "rules"], ["ask", "auto"]] as const)(
    "%j is %s",
    (stored, mode) => {
      expect(parsePermissions(stored)).toBe(mode);
    },
  );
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

describe("withAllowedLines adds several rules at once", () => {
  it("adds each, once, after what the person wrote", () => {
    expect(withAllowedLines("# checks\ngo vet *", ["docker ps *", "head *", "go vet *"])).toBe("# checks\ngo vet *\ndocker ps *\nhead *");
  });

  it("leaves the list as it was with nothing to add", () => {
    expect(withAllowedLines("go vet *\n", [])).toBe("go vet *\n");
  });

  it("adds none when one of them is no rule", () => {
    expect(withAllowedLines("go vet *", ["docker ps *", "Bash"])).toBeNull();
  });
});
