import { describe, expect, it } from "vitest";
import { back, canGoBack, canGoForward, current, forward, push, replace, startHistory } from "./history";

describe("history", () => {
  it("goes back and forward, and a new step drops what lay ahead", () => {
    let h = push(push(startHistory("a"), "b"), "c");
    expect(current(h)).toBe("c");
    h = back(back(h));
    expect(current(h)).toBe("a");
    expect(canGoBack(h)).toBe(false);
    h = forward(h);
    expect(current(h)).toBe("b");
    h = push(h, "d");
    expect(h.entries).toEqual(["a", "b", "d"]);
    expect(canGoForward(h)).toBe(false);
  });

  it("replaces the current step without adding one", () => {
    const h = replace(push(startHistory("a"), "b"), "b2");
    expect(h.entries).toEqual(["a", "b2"]);
    expect(h.index).toBe(1);
  });

  it("stays put at either end", () => {
    const h = startHistory("a");
    expect(back(h)).toBe(h);
    expect(forward(h)).toBe(h);
  });
});
