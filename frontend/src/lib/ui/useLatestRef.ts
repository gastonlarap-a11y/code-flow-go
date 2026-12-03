import { useLayoutEffect, useRef, type RefObject } from "react";

/**
 * A ref that always holds the latest `value`, for handlers bound once — pointer listeners on
 * `window`, Monaco's mouse handler, a native drop channel — that must act on the current props.
 *
 * It is refreshed in a layout effect, after the commit, rather than assigned during render: React
 * may render a component and then discard that render, and a ref written there would hold a value
 * the screen never showed. A layout effect runs before the browser hands the next event to any
 * handler, so a handler never sees a stale value either.
 *
 * Not for a value read *during* render or by a child's layout effect — those run first. Assign
 * the ref inline there, and say why (`EditorView` does).
 */
export function useLatestRef<T>(value: T): RefObject<T> {
  const ref = useRef(value);
  useLayoutEffect(() => {
    ref.current = value;
  });
  return ref;
}
