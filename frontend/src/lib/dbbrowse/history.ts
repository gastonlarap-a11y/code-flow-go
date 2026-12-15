/**
 * A tab's Back/Forward, as a browser keeps them (26-db-browser.md DBB-010).
 *
 * Following a foreign key pushes where it led; going back and then following another drops what lay
 * ahead, the way a browser forgets forward history once a new link is taken.
 */
export interface History<T> {
  entries: T[];
  index: number;
}

export function startHistory<T>(first: T): History<T> {
  return { entries: [first], index: 0 };
}

export function current<T>(history: History<T>): T {
  // `index` always names an entry: every function here keeps it inside `entries`.
  return history.entries[history.index] as T;
}

export function push<T>(history: History<T>, next: T): History<T> {
  return { entries: [...history.entries.slice(0, history.index + 1), next], index: history.index + 1 };
}

/** Replaces where the tab is without adding a step: a new filter or sort on the same table. */
export function replace<T>(history: History<T>, next: T): History<T> {
  const entries = [...history.entries];
  entries[history.index] = next;
  return { entries, index: history.index };
}

export function canGoBack<T>(history: History<T>): boolean {
  return history.index > 0;
}

export function canGoForward<T>(history: History<T>): boolean {
  return history.index < history.entries.length - 1;
}

export function back<T>(history: History<T>): History<T> {
  return canGoBack(history) ? { ...history, index: history.index - 1 } : history;
}

export function forward<T>(history: History<T>): History<T> {
  return canGoForward(history) ? { ...history, index: history.index + 1 } : history;
}
