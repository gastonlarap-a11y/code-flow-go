import { describe, expect, it } from "vitest";
import { fadeEdges } from "./scrollFades";

describe("fadeEdges", () => {
  it("fades nothing when everything fits", () => {
    expect(fadeEdges(0, 300, 300)).toEqual({ start: false, end: false });
  });

  it("fades the end at the start of a strip that runs past its box", () => {
    expect(fadeEdges(0, 600, 300)).toEqual({ start: false, end: true });
  });

  it("fades both edges in the middle", () => {
    expect(fadeEdges(120, 600, 300)).toEqual({ start: true, end: true });
  });

  it("fades only the start at the end, a fraction of a pixel short included", () => {
    expect(fadeEdges(299.5, 600, 300)).toEqual({ start: true, end: false });
  });
});
