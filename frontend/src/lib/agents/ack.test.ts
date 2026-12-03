import { describe, expect, it } from "vitest";
import { createAcker } from "./ack";

describe("createAcker", () => {
  it("keeps one call in flight and sends the latest offset next", async () => {
    const calls: number[] = [];
    let inFlight = 0;
    let maxInFlight = 0;
    const releases: (() => void)[] = [];
    const ack = createAcker((offset) => {
      calls.push(offset);
      inFlight++;
      maxInFlight = Math.max(maxInFlight, inFlight);
      return new Promise<void>((resolve) =>
        releases.push(() => {
          inFlight--;
          resolve();
        }),
      );
    });

    ack(0);
    ack(100);
    ack(300);
    ack(200); // out of order: the highest still wins
    expect(calls).toEqual([0]);

    releases.shift()!();
    await Promise.resolve();
    await Promise.resolve();
    expect(calls).toEqual([0, 300]);

    releases.shift()!();
    await Promise.resolve();
    expect(calls).toEqual([0, 300]);
    expect(maxInFlight).toBe(1);
  });

  it("keeps going after a failed call", async () => {
    const calls: number[] = [];
    const ack = createAcker((offset) => {
      calls.push(offset);
      return offset === 1 ? Promise.reject(new Error("gone")) : Promise.resolve();
    });
    ack(1);
    await Promise.resolve();
    await Promise.resolve();
    ack(2);
    await Promise.resolve();
    expect(calls).toEqual([1, 2]);
  });
});
