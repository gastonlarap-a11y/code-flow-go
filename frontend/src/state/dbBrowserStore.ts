import { create } from "zustand";
import { dbmlIntrospectDatabase } from "../lib/ipc/commands";
import { push, replace, startHistory, back, forward, type History } from "../lib/dbbrowse/history";
import { sameTable, type TableView } from "../lib/dbbrowse/fkNav";
import type { DbTableRef, DbmlSchemaSnapshot } from "../types/domain";

/**
 * The table browser's open tabs and the schemas it has read (26-db-browser.md).
 *
 * A store rather than the view's state so leaving Tools → DB connections and coming back finds the
 * tabs where they were. Nothing here is persisted: a schema is read again on the next start, which
 * is what "fresh" means in DBB-009.
 */
export type DbTab =
  | { kind: "table"; id: string; connectionId: string; history: History<TableView> }
  | { kind: "console"; id: string; connectionId: string; sql: string };

/** A schema as the explorer holds it: still loading, read, or refused with the driver's words. */
export type SchemaState =
  | { status: "loading" }
  | { status: "ready"; snapshot: DbmlSchemaSnapshot }
  | { status: "error"; error: unknown };

interface DbBrowserState {
  tabs: DbTab[];
  activeId: string | null;
  schemas: Record<string, SchemaState>;

  /** Reads (or re-reads) a connection's schema. Each call goes to the database: nothing is cached. */
  loadSchema: (connectionId: string) => Promise<void>;
  /** Opens a table in a new tab, or brings forward the tab already on it with no filter. */
  openTable: (connectionId: string, table: DbTableRef) => void;
  openConsole: (connectionId: string) => void;
  activate: (id: string) => void;
  close: (id: string) => void;
  /** Following a key: a new step in the tab's history. */
  navigate: (id: string, view: TableView) => void;
  /** A new filter or sort: the same step, changed. */
  update: (id: string, view: TableView) => void;
  goBack: (id: string) => void;
  goForward: (id: string) => void;
  setSql: (id: string, sql: string) => void;
  /** A deleted connection takes its tabs and its schema with it. */
  forgetConnection: (connectionId: string) => void;
}

let counter = 0;
const nextId = (prefix: string) => `${prefix}-${++counter}`;

function onTable(state: DbBrowserState, id: string, change: (history: History<TableView>) => History<TableView>) {
  return {
    tabs: state.tabs.map((tab) => (tab.id === id && tab.kind === "table" ? { ...tab, history: change(tab.history) } : tab)),
  };
}

export const useDbBrowserStore = create<DbBrowserState>((set, get) => ({
  tabs: [],
  activeId: null,
  schemas: {},

  loadSchema: async (connectionId) => {
    set((s) => ({ schemas: { ...s.schemas, [connectionId]: { status: "loading" } } }));
    try {
      const snapshot = await dbmlIntrospectDatabase(connectionId);
      set((s) => ({ schemas: { ...s.schemas, [connectionId]: { status: "ready", snapshot } } }));
    } catch (error) {
      set((s) => ({ schemas: { ...s.schemas, [connectionId]: { status: "error", error } } }));
    }
  },

  openTable: (connectionId, table) => {
    const existing = get().tabs.find((tab) => {
      if (tab.kind !== "table" || tab.connectionId !== connectionId) return false;
      const view = tab.history.entries[tab.history.index];
      return view !== undefined && sameTable(view.table, table) && view.filters.length === 0 && view.where === "";
    });
    if (existing) {
      set({ activeId: existing.id });
      return;
    }
    const tab: DbTab = {
      kind: "table",
      id: nextId("table"),
      connectionId,
      history: startHistory<TableView>({ table, filters: [], where: "", orderBy: [] }),
    };
    set((s) => ({ tabs: [...s.tabs, tab], activeId: tab.id }));
  },

  openConsole: (connectionId) => {
    const tab: DbTab = { kind: "console", id: nextId("console"), connectionId, sql: "" };
    set((s) => ({ tabs: [...s.tabs, tab], activeId: tab.id }));
  },

  activate: (id) => set({ activeId: id }),

  close: (id) =>
    set((s) => {
      const index = s.tabs.findIndex((tab) => tab.id === id);
      const tabs = s.tabs.filter((tab) => tab.id !== id);
      if (s.activeId !== id) return { tabs };
      // The neighbour on the left takes focus, as an editor's tabs do; the first tab gives it to the right.
      const neighbour = tabs[Math.max(0, index - 1)];
      return { tabs, activeId: neighbour?.id ?? null };
    }),

  navigate: (id, view) => set((s) => onTable(s, id, (h) => push(h, view))),
  update: (id, view) => set((s) => onTable(s, id, (h) => replace(h, view))),
  goBack: (id) => set((s) => onTable(s, id, back)),
  goForward: (id) => set((s) => onTable(s, id, forward)),

  setSql: (id, sql) =>
    set((s) => ({ tabs: s.tabs.map((tab) => (tab.id === id && tab.kind === "console" ? { ...tab, sql } : tab)) })),

  forgetConnection: (connectionId) =>
    set((s) => {
      const tabs = s.tabs.filter((tab) => tab.connectionId !== connectionId);
      const schemas = { ...s.schemas };
      delete schemas[connectionId];
      const activeId = tabs.some((tab) => tab.id === s.activeId) ? s.activeId : (tabs[0]?.id ?? null);
      return { tabs, schemas, activeId };
    }),
}));
