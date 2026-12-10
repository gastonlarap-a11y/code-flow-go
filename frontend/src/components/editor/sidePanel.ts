/** What the editor's side column can hold. */
export type SidePanel = "files" | "search" | "anchors" | "debug" | "repo";

export interface SidePanelState<P extends string = SidePanel> {
  panel: P;
  open: boolean;
}

/**
 * A press of a rail button. The button of the panel on screen folds the column, as in VS Code; any
 * other opens the column on its panel. A folded column keeps the panel it held, so pressing that
 * button again opens it as it was.
 */
export function pressRailButton<P extends string>(state: SidePanelState<P>, pressed: P): SidePanelState<P> {
  if (state.open && state.panel === pressed) return { panel: pressed, open: false };
  return { panel: pressed, open: true };
}
