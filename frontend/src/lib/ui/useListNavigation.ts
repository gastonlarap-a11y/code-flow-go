import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { listKey } from "./listKeys";

/**
 * A highlighted row moved from the field of a `PickerModal` (`listKeys.ts` says which keys).
 *
 * The highlight goes back to the first row whenever the list is a new one: the caller calls
 * `reset()` where the query changes, rather than in an effect, which would paint one frame with the
 * old index first. `active` is clamped to the list, so a list that shrank never points past its end.
 *
 * Rows mark themselves `data-active`; the one marked is kept in view inside `listRef`.
 */
export function useListNavigation(count: number, onPick: (index: number) => void) {
  const [index, setIndex] = useState(0);
  const listRef = useRef<HTMLDivElement>(null);
  const active = count === 0 ? -1 : Math.min(index, count - 1);

  useEffect(() => {
    // `scrollIntoView` is missing in jsdom, hence the optional call.
    listRef.current?.querySelector('[data-active="true"]')?.scrollIntoView?.({ block: "nearest" });
  }, [active]);

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    const action = listKey(event.key, event.metaKey || event.ctrlKey, active, count);
    if (!action) return;
    event.preventDefault();
    if (action.kind === "move") setIndex(action.index);
    else onPick(action.index);
  };

  return { active, setActive: setIndex, reset: () => setIndex(0), listRef, onKeyDown };
}
