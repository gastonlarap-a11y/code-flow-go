import { describe, expect, it } from "vitest";
import type { PrCheck } from "../types/domain";
import { orderChecks, tallyChecks } from "./prChecks";

const check = (name: string, state: PrCheck["state"]): PrCheck => ({ name, state, url: "", detail: "" });

describe("tallyChecks", () => {
  it("counts each state, with skipped and cancelled as one", () => {
    const checks = [
      check("a", "passed"),
      check("b", "failed"),
      check("c", "failed"),
      check("d", "running"),
      check("e", "skipped"),
      check("f", "cancelled"),
    ];

    expect(tallyChecks(checks)).toEqual({ failed: 2, running: 1, passed: 1, other: 2 });
  });

  it("is all zeroes for no checks", () => {
    expect(tallyChecks([])).toEqual({ failed: 0, running: 0, passed: 0, other: 0 });
  });
});

describe("orderChecks", () => {
  it("puts what failed first and keeps the host's order within a state", () => {
    const checks = [check("lint", "passed"), check("unit", "failed"), check("deploy", "running"), check("e2e", "failed"), check("docs", "skipped")];

    expect(orderChecks(checks).map((c) => c.name)).toEqual(["unit", "e2e", "deploy", "docs", "lint"]);
  });

  it("leaves the list it was given alone", () => {
    const checks = [check("lint", "passed"), check("unit", "failed")];

    orderChecks(checks);

    expect(checks.map((c) => c.name)).toEqual(["lint", "unit"]);
  });
});
