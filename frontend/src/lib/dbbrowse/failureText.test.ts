import { describe, expect, it } from "vitest";
import { failureText } from "./failureText";

describe("failureText", () => {
  it("keeps the driver's words from a refused connection", () => {
    expect(failureText(new Error("DB_CONNECTION_REFUSED: dial tcp: connection refused"))).toBe("dial tcp: connection refused");
  });

  it("uses an error's message, a string as it is, and anything else as JSON", () => {
    expect(failureText(new Error("unknown column"))).toBe("unknown column");
    expect(failureText("plain")).toBe("plain");
    expect(failureText({ code: 1 })).toBe('{"code":1}');
  });
});
