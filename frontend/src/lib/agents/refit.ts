/** A terminal's size in cells. */
export interface CellSize {
  cols: number;
  rows: number;
}

/** What a refitter needs from the pane it fits. */
export interface RefitTarget {
  /** Fits the terminal to its container and returns the size it took, or null while the container has none. */
  fit: () => CellSize | null;
  /** Tells the PTY the terminal's size. */
  send: (size: CellSize) => void;
  /** Runs a callback before the next paint; `requestAnimationFrame` outside tests. */
  frame?: (callback: () => void) => number;
  cancel?: (handle: number) => void;
}

export interface Refitter {
  /** Asks for a fit before the next paint; several asks in one frame make one fit. */
  schedule: () => void;
  /** The replay has been parsed: fit now, and from here on every scheduled fit reaches the PTY. */
  ready: () => void;
  dispose: () => void;
}

/**
 * Keeps a console pane and its PTY at the same size (AGT-002).
 *
 * Nothing is fitted or sent before the replay has been parsed. A resize sent earlier was undone a
 * moment later, when the snapshot resized xterm back to the size its output was laid out at, and
 * each extra reflow under an agent left its redraws out of place. After that, a burst of
 * ResizeObserver callbacks makes one fit per frame, and the PTY hears only of a size that changed —
 * every resize is a SIGWINCH, and a full redraw, for the program running in it.
 */
export function createRefitter(target: RefitTarget): Refitter {
  const frame = target.frame ?? ((callback: () => void) => requestAnimationFrame(callback));
  const cancel = target.cancel ?? ((handle: number) => cancelAnimationFrame(handle));
  let replayed = false;
  let disposed = false;
  let pending: number | null = null;
  let sent: CellSize | null = null;

  const run = () => {
    pending = null;
    if (disposed || !replayed) return;
    const size = target.fit();
    if (!size) return;
    if (sent && sent.cols === size.cols && sent.rows === size.rows) return;
    sent = size;
    target.send(size);
  };

  return {
    schedule: () => {
      if (disposed || !replayed || pending !== null) return;
      pending = frame(run);
    },
    ready: () => {
      if (disposed) return;
      replayed = true;
      if (pending !== null) cancel(pending);
      run();
    },
    dispose: () => {
      disposed = true;
      if (pending !== null) cancel(pending);
      pending = null;
    },
  };
}
