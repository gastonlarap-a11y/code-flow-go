import { describe, expect, it } from "vitest";
import { commentAt, feedbackMessage, flagsAt, outcomeOf, withComment } from "./workCheck";
import type { AgentWorkFlag, AgentWorkReport } from "../../types/domain";

const flag = (fields: Partial<AgentWorkFlag>): AgentWorkFlag => ({ kind: "test_skipped", file: "a_test.go", line: 12, detail: "t.Skip()", ...fields });

const report = (fields: Partial<AgentWorkReport>): AgentWorkReport => ({ verification: null, flags: [], ...fields });

const failing = { command: "go test ./...", passed: false, output: "--- FAIL: TestX\n    want 1, got 2\nFAIL" };

describe("outcomeOf", () => {
  it("ranks a failing command over flags, and flags over a pass", () => {
    expect(outcomeOf(report({ verification: failing, flags: [flag({})] }))).toBe("failed");
    expect(outcomeOf(report({ verification: { ...failing, passed: true }, flags: [flag({})] }))).toBe("flagged");
    expect(outcomeOf(report({ verification: { ...failing, passed: true } }))).toBe("passed");
    expect(outcomeOf(report({}))).toBe("clean");
  });
});

describe("flagsAt", () => {
  it("finds the flags of one line of one file", () => {
    const found = report({ flags: [flag({}), flag({ file: "b_test.go" }), flag({ kind: "test_deleted", line: 0, detail: "" })] });
    expect(flagsAt(found, "a_test.go", 12)).toEqual([flag({})]);
    expect(flagsAt(found, "a_test.go", 13)).toEqual([]);
    // A flag about a whole file belongs to no line, not to every line numbered zero.
    expect(flagsAt(found, "a_test.go", 0)).toEqual([]);
    expect(flagsAt(null, "a_test.go", 12)).toEqual([]);
  });
});

describe("withComment", () => {
  const first = { path: "b.ts", line: 9, text: "Why?" };

  it("keeps one comment per line, in the files' own order", () => {
    const two = withComment(withComment([], first), { path: "a.go", line: 30, text: "Rename." });
    expect(two.map((c) => `${c.path}:${c.line}`)).toEqual(["a.go:30", "b.ts:9"]);

    const edited = withComment(two, { ...first, text: "Why not the helper?" });
    expect(edited).toHaveLength(2);
    expect(commentAt(edited, "b.ts", 9)?.text).toBe("Why not the helper?");
  });

  it("removes a comment left blank", () => {
    expect(withComment([first], { ...first, text: "  " })).toEqual([]);
    expect(commentAt([], "b.ts", 9)).toBeUndefined();
  });
});

describe("feedbackMessage", () => {
  it("is the note alone when the findings are not asked for", () => {
    expect(feedbackMessage("  Use the existing helper.\nNot a new one. ", report({ verification: failing }), false)).toBe(
      "Use the existing helper. Not a new one.",
    );
  });

  it("adds the failing command and the flags, on one line", () => {
    const message = feedbackMessage(
      "Fix it.",
      report({ verification: failing, flags: [flag({}), flag({ kind: "test_deleted", file: "old_test.go", line: 0, detail: "" })] }),
      true,
    );
    expect(message).not.toContain("\n");
    expect(message.startsWith("Fix it. — The verification command `go test ./...` fails.")).toBe(true);
    expect(message).toContain("--- FAIL: TestX want 1, got 2 FAIL");
    expect(message).toContain("test skipped (a_test.go:12); test file deleted (old_test.go)");
  });

  it("says nothing about a command that passed", () => {
    expect(feedbackMessage("", report({ verification: { ...failing, passed: true } }), true)).toBe("");
  });

  it("sends only the end of a long output", () => {
    const long = report({ verification: { ...failing, output: `${"x".repeat(5000)} THE END` } });
    const message = feedbackMessage("", long, true);
    expect(message.endsWith("THE END")).toBe(true);
    expect(message.length).toBeLessThan(1700);
  });

  it("carries what was said about particular lines, each with its place", () => {
    const comments = [
      { path: "a.go", line: 12, text: "Use the store's clock,\nnot time.Now." },
      { path: "b.ts", line: 3, text: "   " },
      { path: "b.ts", line: 40, text: "Name this." },
    ];
    expect(feedbackMessage("Two things.", null, false, comments)).toBe(
      "Two things. — Review comments: a.go:12 — Use the store's clock, not time.Now.; b.ts:40 — Name this.",
    );
    expect(feedbackMessage("", null, false, comments).startsWith("Review comments: a.go:12")).toBe(true);
  });

  it("is empty when there is nothing to send", () => {
    expect(feedbackMessage("  ", null, true)).toBe("");
    expect(feedbackMessage("", report({}), true)).toBe("");
  });
});
