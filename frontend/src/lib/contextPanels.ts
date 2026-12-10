import type { ModuleId } from "./modules";

/** The distinct context columns that exist. Fewer than there are modules, on purpose. */
export type PanelId = "repo" | "api";

/**
 * Which column each module reads.
 *
 * The four history modules share one panel because they share one context — the open project's
 * branches, stashes and pull requests. That is not four panels that happen to look alike; it is one
 * panel four modules read, and saying so here is what stops it from being copied into four. Which
 * project is open is not this panel's to say any more: the list is in the navigation column, on
 * screen in every view (UX-REDESIGN IV.8).
 *
 * `Record<ModuleId, …>` is the coupling worth having, same as `MODULE_VIEWS` in `App.tsx`: register
 * a module in `lib/modules.ts` without deciding what its context column shows and this stops
 * compiling. `null` is a decision too — Home is a full-width hub, and a column of repository
 * context beside it would be the sidebar it exists to make unnecessary.
 */
export const MODULE_PANEL: Record<ModuleId, PanelId | null> = {
  home: null,
  graph: "repo",
  // Changes and the editor have a side column of their own, switched by their activity rail, and
  // the repository's contents are one of its panels there: a second column beside it was three
  // columns before the content (OWN_SIDE_COLUMN).
  changes: null,
  // The repo panel holds the pull-request list, which is where the PR to review is picked.
  review: "repo",
  editor: null,
  // The schema designer carries its own document picker in its toolbar, and the column beside it
  // is where the diagram needs the width. The repo panel would answer a question it is not asking.
  dbml: null,
  // Same, and more so: the diagram editor already spends two columns of its own on the stencil
  // palette and what is selected.
  diagram: null,
  // The code map carries its own search column, and its flows need the width the repo panel would
  // take.
  codemap: null,
  // Its session list is part of the view, beside the grid it controls.
  agents: null,
  api: "api",
  // Its list of connections is part of the view, and it follows no repository the repo panel could
  // describe.
  dbconnections: null,
};

/**
 * Whether a view has a context column at all. Six of eleven have none, and the status bar's toggle
 * for the column says so rather than toggling something nobody can see.
 */
export function hasContextPanel(view: ModuleId): boolean {
  return MODULE_PANEL[view] !== null || OWN_SIDE_COLUMN.has(view);
}

/**
 * The views whose side column is their own, with the repository's contents as one panel of it
 * (UX-REDESIGN IV.14). The status bar's toggle and ⌘B fold that column, as they fold the context
 * column elsewhere: one side column per view, and one control for it.
 */
export const OWN_SIDE_COLUMN: ReadonlySet<ModuleId> = new Set<ModuleId>(["changes", "editor"]);
