import { describe, expect, it } from "vitest";
import { type CellSize, createRefitter } from "./refit";

function harness(sizes: (CellSize | null)[]) {
  const sent: CellSize[] = [];
  const frames = new Map<number, () => void>();
  let next = 1;
  let fits = 0;
  const refitter = createRefitter({
    fit: () => {
      fits++;
      return sizes.length > 1 ? (sizes.shift() ?? null) : (sizes[0] ?? null);
    },
    send: (size) => sent.push(size),
    frame: (callback) => {
      frames.set(next, callback);
      return next++;
    },
    cancel: (handle) => frames.delete(handle),
  });
  const paint = () => {
    const due = [...frames.values()];
    frames.clear();
    for (const callback of due) callback();
  };
  return { refitter, sent, paint, frames, fits: () => fits };
}

describe("createRefitter", () => {
  it("neither fits nor sends before the replay is parsed", () => {
    const { refitter, sent, paint, fits } = harness([{ cols: 120, rows: 40 }]);
    refitter.schedule();
    paint();
    expect(fits()).toBe(0);
    expect(sent).toEqual([]);
  });

  it("fits and sends at once when the replay is parsed", () => {
    const { refitter, sent } = harness([{ cols: 120, rows: 40 }]);
    refitter.ready();
    expect(sent).toEqual([{ cols: 120, rows: 40 }]);
  });

  it("makes one fit of a burst of asks in a frame", () => {
    const { refitter, sent, paint, fits } = harness([
      { cols: 120, rows: 40 },
      { cols: 90, rows: 30 },
    ]);
    refitter.ready();
    refitter.schedule();
    refitter.schedule();
    refitter.schedule();
    paint();
    expect(fits()).toBe(2);
    expect(sent).toEqual([
      { cols: 120, rows: 40 },
      { cols: 90, rows: 30 },
    ]);
  });

  it("tells the PTY only of a size that changed", () => {
    const { refitter, sent, paint } = harness([{ cols: 120, rows: 40 }]);
    refitter.ready();
    refitter.schedule();
    paint();
    expect(sent).toHaveLength(1);
  });

  it("sends nothing while the pane has no size", () => {
    const { refitter, sent } = harness([null]);
    refitter.ready();
    expect(sent).toEqual([]);
  });

  it("does nothing once disposed", () => {
    const { refitter, sent, paint, frames } = harness([
      { cols: 120, rows: 40 },
      { cols: 80, rows: 24 },
    ]);
    refitter.ready();
    refitter.schedule();
    refitter.dispose();
    expect(frames.size).toBe(0);
    paint();
    refitter.schedule();
    expect(sent).toEqual([{ cols: 120, rows: 40 }]);
  });
});
