import { describe, expect, it } from "vitest";
import { orderTotal } from "./price";

describe("orderTotal", () => {
  it.only("sums the lines", () => {
    expect(orderTotal([{ sku: "a", unitPrice: 10, quantity: 2 }], { id: "c", discount: { percent: 0 } })).toBe(20);
  });

  it("applies the discount", () => {
    expect(orderTotal([{ sku: "a", unitPrice: 100, quantity: 1 }], { id: "c", discount: { percent: 10 } })).toBe(90);
  });
});
