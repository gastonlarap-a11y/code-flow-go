import { create } from "zustand";
import { dbReadSchema, getSetting, setSetting } from "../lib/ipc/commands";
import { push, replace, startHistory, back, forward, type History } from "../lib/dbbrowse/history";
import { sameTable, type TableView } from "../lib/dbbrowse/fkNav";
import type { DbTableRef, DbmlSchemaSnapshot } from "../types/domain";

/**
 * The table browser's open tabs and the schemas it has read (26-db-browser.md).
 *
 * A store rather than the view's state so leaving Tools → DB connections and coming back finds the
 * tabs where they were. A schema is read once per session and kept, by Go as well, until ↻ asks
 * for it again (DBB-009); the consoles' text is the one thing kept, as DataGrip keeps its consoles: in
 * `app_settings` under `db-consoles:{connectionId}`, a JSON list with one text per console.
 */
export type DbTab =
  | { kind: "table"; id: string; connectionId: string; history: History<TableView> }
  /** `number` tells a connection's consoles apart: «QA · console», «QA · console 2». */
  | { kind: "console"; id: string; connectionId: string; sql: string; number: number };

/** A schema as the explorer holds it: still loading, read, or refused with the driver's words. */
export type SchemaState =
  | { status: "loading" }
  | { status: "ready"; snapshot: DbmlSchemaSnapshot }
  | { status: "error"; error: unknown };

interface DbBrowserState {
  tabs: DbTab[];
  activeId: string | null;
  schemas: Record<string, SchemaState>;

  /**
   * Reads a connection's schema: the one Go keeps, or — with `refresh` — the database's own. Only the
   * schemas the connection picked are read (DBB-015).
   */
  loadSchema: (connectionId: string, refresh?: boolean) => Promise<void>;
  /**
   * Opens a table in a new tab, or brings forward the tab already on it with no filter. With `view`,
   * the tab starts there — a followed key's filter — and is always a new one (DBB-010).
   */
  openTable: (connectionId: string, table: DbTableRef, view?: TableView) => void;
  /** A new console, with `sql` in it, made the active tab. */
  openConsole: (connectionId: string, sql?: string) => void;
  /** Reopens the consoles saved for these connections — once per connection per session. */
  restoreConsoles: (connectionIds: string[]) => Promise<void>;
  /** The console's result panel height, shared by every console. */
  resultsHeight: number;
  setResultsHeight: (height: number) => void;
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

/** The `app_settings` key a connection's consoles are kept under. Go deletes it with the connection. */
export const consolesKey = (connectionId: string) => `db-consoles:${connectionId}`;

/** Connections whose saved consoles were read this session; only those are written back. */
const restored = new Set<string>();
const saveTimers = new Map<string, ReturnType<typeof setTimeout>>();
/** How long typing may pause before the text is written. */
export const SAVE_DELAY_MS = 400;

/** Writes a connection's consoles, a moment after the last change to them. */
function saveConsoles(connectionId: string) {
  if (!restored.has(connectionId)) return;
  const pending = saveTimers.get(connectionId);
  if (pending) clearTimeout(pending);
  saveTimers.set(
    connectionId,
    setTimeout(() => {
      saveTimers.delete(connectionId);
      const texts = useDbBrowserStore
        .getState()
        .tabs.flatMap((tab) => (tab.kind === "console" && tab.connectionId === connectionId ? [tab.sql] : []));
      // A failed write loses at most the text typed since the last one; it says so rather than vanish.
      setSetting(consolesKey(connectionId), JSON.stringify(texts)).catch((e: unknown) => console.error("saving the SQL consoles", e));
    }, SAVE_DELAY_MS),
  );
}

/** The next free console number of a connection. */
function nextNumber(tabs: DbTab[], connectionId: string): number {
  let highest = 0;
  for (const tab of tabs) if (tab.kind === "console" && tab.connectionId === connectionId) highest = Math.max(highest, tab.number);
  return highest + 1;
}

/** Reads what a saved list holds, and nothing that is not a list of texts. */
function parseSaved(raw: string | null): string[] {
  if (raw === null || raw === "") return [];
  try {
    const value: unknown = JSON.parse(raw);
    return Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : [];
  } catch {
    return [];
  }
}

/** Forgets what this session restored and is about to save. For tests, which share the module. */
export function resetConsolePersistence() {
  restored.clear();
  for (const timer of saveTimers.values()) clearTimeout(timer);
  saveTimers.clear();
}

function onTable(state: DbBrowserState, id: string, change: (history: History<TableView>) => History<TableView>) {
  return {
    tabs: state.tabs.map((tab) => (tab.id === id && tab.kind === "table" ? { ...tab, history: change(tab.history) } : tab)),
  };
}

export const useDbBrowserStore = create<DbBrowserState>((set, get) => ({
  tabs: [],
  activeId: null,
  schemas: {},

  loadSchema: async (connectionId, refresh = false) => {
    set((s) => ({ schemas: { ...s.schemas, [connectionId]: { status: "loading" } } }));
    try {
      const snapshot = await dbReadSchema(connectionId, refresh);
      set((s) => ({ schemas: { ...s.schemas, [connectionId]: { status: "ready", snapshot } } }));
    } catch (error) {
      set((s) => ({ schemas: { ...s.schemas, [connectionId]: { status: "error", error } } }));
    }
  },

  openTable: (connectionId, table, view) => {
    const filtered = view !== undefined && (view.filters.length > 0 || view.where !== "");
    const existing = filtered ? undefined : get().tabs.find((tab) => {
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
      history: startHistory<TableView>(view ?? { table, filters: [], where: "", orderBy: [] }),
    };
    set((s) => ({ tabs: [...s.tabs, tab], activeId: tab.id }));
  },

  openConsole: (connectionId, sql = "") => {
    set((s) => {
      const tab: DbTab = { kind: "console", id: nextId("console"), connectionId, sql, number: nextNumber(s.tabs, connectionId) };
      return { tabs: [...s.tabs, tab], activeId: tab.id };
    });
    saveConsoles(connectionId);
  },

  restoreConsoles: async (connectionIds) => {
    const pending = connectionIds.filter((id) => !restored.has(id));
    await Promise.all(
      pending.map(async (connectionId) => {
        let texts: string[] = [];
        try {
          texts = parseSaved(await getSetting(consolesKey(connectionId)));
        } catch (e) {
          // Not marked restored: writing now would replace what could not be read.
          console.error("reading the saved SQL consoles", e);
          return;
        }
        restored.add(connectionId);
        if (texts.length === 0) return;
        set((s) => {
          const tabs = [...s.tabs];
          for (const sql of texts) {
            tabs.push({ kind: "console", id: nextId("console"), connectionId, sql, number: nextNumber(tabs, connectionId) });
          }
          return { tabs, activeId: s.activeId ?? tabs.at(-1)?.id ?? null };
        });
      }),
    );
  },

  resultsHeight: 260,
  setResultsHeight: (height) => set({ resultsHeight: height }),

  activate: (id) => set({ activeId: id }),

  close: (id) => {
    const closing = get().tabs.find((tab) => tab.id === id);
    set((s) => {
      const index = s.tabs.findIndex((tab) => tab.id === id);
      const tabs = s.tabs.filter((tab) => tab.id !== id);
      if (s.activeId !== id) return { tabs };
      // The neighbour on the left takes focus, as an editor's tabs do; the first tab gives it to the right.
      const neighbour = tabs[Math.max(0, index - 1)];
      return { tabs, activeId: neighbour?.id ?? null };
    });
    if (closing?.kind === "console") saveConsoles(closing.connectionId);
  },

  navigate: (id, view) => set((s) => onTable(s, id, (h) => push(h, view))),
  update: (id, view) => set((s) => onTable(s, id, (h) => replace(h, view))),
  goBack: (id) => set((s) => onTable(s, id, back)),
  goForward: (id) => set((s) => onTable(s, id, forward)),

  setSql: (id, sql) => {
    set((s) => ({ tabs: s.tabs.map((tab) => (tab.id === id && tab.kind === "console" ? { ...tab, sql } : tab)) }));
    const tab = get().tabs.find((t) => t.id === id);
    if (tab) saveConsoles(tab.connectionId);
  },

  forgetConnection: (connectionId) => {
    // Go deletes the saved consoles with the connection; nothing is written back.
    restored.delete(connectionId);
    const pending = saveTimers.get(connectionId);
    if (pending) clearTimeout(pending);
    saveTimers.delete(connectionId);
    set((s) => {
      const tabs = s.tabs.filter((tab) => tab.connectionId !== connectionId);
      const schemas = { ...s.schemas };
      delete schemas[connectionId];
      const activeId = tabs.some((tab) => tab.id === s.activeId) ? s.activeId : (tabs[0]?.id ?? null);
      return { tabs, schemas, activeId };
    });
  },
}));
