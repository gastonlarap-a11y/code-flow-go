import { describe, expect, it } from "vitest";

// The markdown `backend/findings.Render` writes from a structured answer. Read from the backend's
// own testdata — the Go half (`backend/findings/findings_test.go`) asserts the same file
// byte-for-byte and parses it with the two Go parsers, so all four readers agree on one text.
import reviewGolden from "../../../backend/findings/testdata/review.golden.md?raw";
import ticketGolden from "../../../backend/findings/testdata/ticket.golden.md?raw";

import { parseAnalysis } from "./parseAnalysis";
import { parseTicketVerdict, splitTicketReview } from "./parseTicketVerdict";

describe("the markdown rendered from structured findings", () => {
  it("parses as the review the Go parser reads", () => {
    const parsed = parseAnalysis(reviewGolden);

    expect(parsed.grades).toEqual({ reliability: "C", security: "D", maintainability: "B" });
    expect(parsed.selfReportedGate).toBe("FAILED");
    expect(parsed.findings.map((f) => f.id)).toEqual(["F-001", "F-002", "F-003"]);
    expect(parsed.findings.map((f) => f.category)).toEqual([
      "sql-injection",
      "null-dereference",
      "leftover-debug",
    ]);
    expect(parsed.findings.map((f) => f.severity)).toEqual(["critical", "warning", "info"]);
    const [first] = parsed.findings;
    expect(first?.location).toEqual({ file: "src/api/users.ts", startLine: 12, endLine: 14 });
    expect(first?.exampleLang).toBe("ts");
    expect(first?.confidence).toBe(95);
    expect(parsed.strengths).toEqual(["Los tests nuevos cubren el caso del usuario borrado."]);
    expect(parsed.notes).toHaveLength(1);
  });

  it("parses as the ticket verdict the Go parser reads", () => {
    const { findings } = splitTicketReview(ticketGolden);
    expect(parseAnalysis(findings).findings).toHaveLength(1);

    const verdict = parseTicketVerdict(ticketGolden);
    expect(verdict?.criteria.map((c) => [c.id, c.verdict])).toEqual([
      ["AC-1", "cumple"],
      ["AC-2", "no verificable"],
    ]);
    expect(verdict?.coverage?.coverage).toBe("incompleta");
    expect(verdict?.coverage?.relevant).toBe(true);
  });
});
