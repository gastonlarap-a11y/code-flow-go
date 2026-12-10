import { create } from "zustand";
import { getSetting, setSetting } from "../lib/ipc/commands";
import { SIDE_OPEN_KEY, useUiStore } from "./uiStore";

export type LayoutKey =
  | "navWidth"
  | "sidebarWidth"
  | "graphDiffWidth"
  | "changesListWidth"
  | "settingsNavWidth"
  | "editorTreeWidth"
  | "graphColRefs"
  | "graphColAuthor"
  | "graphColHash"
  | "graphColDate"
  | "graphColMessage"
  | "aiPanelWidth"
  | "terminalPanelHeight"
  | "apiSidebarWidth"
  | "apiSnippetWidth"
  | "apiResponseHeight"
  | "dbmlEditorWidth";

const STORAGE_KEYS: Record<LayoutKey, string> = {
  navWidth: "layout_nav_width",
  sidebarWidth: "layout_sidebar_width",
  graphDiffWidth: "layout_graph_diff_width",
  changesListWidth: "layout_changes_list_width",
  settingsNavWidth: "layout_settings_nav_width",
  editorTreeWidth: "layout_editor_tree_width",
  graphColRefs: "layout_graph_col_refs",
  graphColAuthor: "layout_graph_col_author",
  graphColHash: "layout_graph_col_hash",
  graphColDate: "layout_graph_col_date",
  graphColMessage: "layout_graph_col_message",
  aiPanelWidth: "layout_ai_panel_width",
  terminalPanelHeight: "layout_terminal_panel_height",
  apiSidebarWidth: "layout_api_sidebar_width",
  apiSnippetWidth: "layout_api_snippet_width",
  apiResponseHeight: "layout_api_response_height",
  dbmlEditorWidth: "layout_dbml_editor_width",
};

export const LAYOUT_DEFAULTS: Record<LayoutKey, number> = {
  // The navigation column. Wide enough for a repository's name beside its folder, which is what
  // the column is for now that it lists them (UX-REDESIGN IV.8).
  navWidth: 200,
  sidebarWidth: 256,
  graphDiffWidth: 440,
  changesListWidth: 288,
  settingsNavWidth: 208,
  editorTreeWidth: 260,
  graphColRefs: 200,
  graphColAuthor: 130,
  graphColHash: 70,
  graphColDate: 70,
  graphColMessage: 360,
  aiPanelWidth: 340,
  terminalPanelHeight: 260,
  apiSidebarWidth: 288,
  apiSnippetWidth: 420,
  apiResponseHeight: 320,
  // The schema designer opened with the editor and the diagram at half the window each, which is
  // the wrong default for the thing people look at: a diagram needs the room and the source is
  // read in glances. 420 is wide enough for a `Table` block without wrapping.
  dbmlEditorWidth: 420,
};

/** The navigation column folded to its rail of icons. A flag, not a width: the rail's width is fixed. */
const NAV_COLLAPSED_KEY = "layout_nav_collapsed";

interface LayoutState {
  sizes: Record<LayoutKey, number>;
  navCollapsed: boolean;
  setNavCollapsed: (collapsed: boolean) => void;
  init: () => Promise<void>;
  /** Live update while dragging — cheap, no disk write. */
  setSize: (key: LayoutKey, value: number) => void;
  /** Called once on drag end to persist the final value. */
  commitSize: (key: LayoutKey, value: number) => void;
}

export const useLayoutStore = create<LayoutState>((set) => ({
  sizes: { ...LAYOUT_DEFAULTS },
  navCollapsed: false,

  setNavCollapsed: (collapsed) => {
    set({ navCollapsed: collapsed });
    void setSetting(NAV_COLLAPSED_KEY, collapsed ? "true" : "false");
  },

  init: async () => {
    const loaded = await Promise.all(
      (Object.keys(STORAGE_KEYS) as LayoutKey[]).map(async (key) => {
        const raw = await getSetting(STORAGE_KEYS[key]).catch(() => null);
        const num = raw ? Number(raw) : NaN;
        return [key, Number.isFinite(num) ? num : LAYOUT_DEFAULTS[key]] as const;
      }),
    );
    const collapsed = await getSetting(NAV_COLLAPSED_KEY).catch(() => null);
    // The view's side column, folded or not, as it was left (UX-REDESIGN IV.14): open unless said.
    const sideOpen = await getSetting(SIDE_OPEN_KEY).catch(() => null);
    useUiStore.setState({ contextPanelOpen: sideOpen !== "false" });
    set({ sizes: Object.fromEntries(loaded) as Record<LayoutKey, number>, navCollapsed: collapsed === "true" });
  },

  setSize: (key, value) => set((s) => ({ sizes: { ...s.sizes, [key]: value } })),

  commitSize: (key, value) => {
    void setSetting(STORAGE_KEYS[key], String(Math.round(value)));
  },
}));
