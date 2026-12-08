import { describe, expect, it } from "vitest";
import { keyedSize } from "./resizeKeys";

const column = { axis: "x" as const, value: 300, min: 200, max: 600 };

describe("keyedSize", () => {
  it("grows and shrinks a column with the horizontal arrows, four times as far with Shift", () => {
    expect(keyedSize("ArrowRight", false, column)).toBe(316);
    expect(keyedSize("ArrowLeft", false, column)).toBe(284);
    expect(keyedSize("ArrowRight", true, column)).toBe(364);
  });

  it("flips the direction for a panel anchored to the far edge, as a drag does", () => {
    expect(keyedSize("ArrowLeft", false, { ...column, invert: true })).toBe(316);
  });

  it("answers a row to the vertical arrows only", () => {
    const row = { ...column, axis: "y" as const };
    expect(keyedSize("ArrowDown", false, row)).toBe(316);
    expect(keyedSize("ArrowRight", false, row)).toBeNull();
  });

  it("stays within its bounds, and Home and End go to them", () => {
    expect(keyedSize("ArrowLeft", true, { ...column, value: 210 })).toBe(200);
    expect(keyedSize("Home", false, column)).toBe(200);
    expect(keyedSize("End", false, column)).toBe(600);
  });

  it("leaves every other key alone", () => {
    expect(keyedSize("Enter", false, column)).toBeNull();
  });
});
