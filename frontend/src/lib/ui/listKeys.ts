/**
 * The keys of a search-first list (`PickerModal`): the field keeps the focus and the arrows move a
 * highlighted row under it.
 *
 * The command palette and "go to file" both needed this. Go to file had it written inline; the
 * command palette had none, and Enter took the first row whatever the person had pointed at. One
 * copy, as a pure function, is what the two share and what the tests drive.
 *
 * Home and End are left to the field: the caret is in it, and moving to the start of what was typed
 * is what those keys do there. The first and last rows are `Mod+↑` and `Mod+↓`, as in a macOS list.
 */
export type ListKeyAction = { kind: "move"; index: number } | { kind: "pick"; index: number } | null;

export function listKey(key: string, mod: boolean, active: number, count: number): ListKeyAction {
  if (count <= 0) return null;
  const current = Math.min(Math.max(active, 0), count - 1);
  switch (key) {
    case "ArrowDown":
      // Past the last row is the first: a long list is walked faster round the end than back up it.
      return { kind: "move", index: mod ? count - 1 : (current + 1) % count };
    case "ArrowUp":
      return { kind: "move", index: mod ? 0 : (current - 1 + count) % count };
    case "Enter":
      return { kind: "pick", index: current };
    default:
      return null;
  }
}
