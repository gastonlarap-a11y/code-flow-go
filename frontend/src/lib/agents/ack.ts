/**
 * A pane's acknowledgements of what it has drawn, for Go's flow control (AGT-007).
 *
 * Only the latest offset matters — Go keeps the highest it was told — so at most one call is in
 * flight and whatever arrives meanwhile replaces the pending one. A flood of batches costs one
 * round-trip per bridge latency, not one per batch.
 */
export function createAcker(send: (offset: number) => Promise<void>): (offset: number) => void {
  let sending = false;
  let pending: number | null = null;

  const drain = async () => {
    sending = true;
    while (pending !== null) {
      const offset = pending;
      pending = null;
      // A session that just ended has nothing to pause; its exit event says so.
      await send(offset).catch(() => {});
    }
    sending = false;
  };

  return (offset) => {
    pending = pending === null ? offset : Math.max(pending, offset);
    // Fire and forget: the next acknowledgement supersedes this one, and failures are swallowed above.
    if (!sending) void drain();
  };
}
