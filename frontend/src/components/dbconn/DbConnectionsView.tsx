import { useEffect, useState } from "react";
import { Cable, Plus, SquareTerminal, Table2, X } from "lucide-react";
import { Button } from "../common/Button";
import { PanelHeader } from "../common/PanelHeader";
import { SkeletonRows } from "../common/Skeleton";
import { EmptyState } from "../common/EmptyState";
import { CARD } from "../common/panelChrome";
import { dbmlListConnections } from "../../lib/ipc/commands";
import { pushErrorToast } from "../../state/toastStore";
import { useT } from "../../state/languageStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import type { DbmlConnection } from "../../types/domain";
import { ConnectionModal } from "./ConnectionModal";
import { draftOf, emptyDraft, type Draft } from "./connectionDraft";
import { DbExplorer } from "./DbExplorer";
import { SqlConsole } from "./SqlConsole";
import { TableGrid } from "./TableGrid";
import { tableLabel } from "../../lib/dbbrowse/fkNav";
import { current } from "../../lib/dbbrowse/history";
import { useDbBrowserStore, type DbTab } from "../../state/dbBrowserStore";

/**
 * Tools → DB connections: the active workspace's databases (DBML-023), browsed as DataGrip does — a
 * tree of their tables on the left, the open tables and SQL consoles as tabs on the right
 * (26-db-browser.md).
 *
 * Creating and editing a connection is a dialog over it (`ConnectionModal`), never a form in the
 * tabs' place: with nothing open the right side is an empty panel that says how to open something.
 */
export function DbConnectionsView() {
  const t = useT();
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const workspaces = useWorkspaceStore((s) => s.workspaces);

  /**
   * The list and the workspace it was read for. A list read for another workspace is not shown, so
   * switching workspace shows the skeleton rather than the last one's connections — "loading" and
   * "there are none" are different screens.
   */
  const [loaded, setLoaded] = useState<{ workspaceId: string; connections: DbmlConnection[] } | null>(null);
  const [editing, setEditing] = useState<Draft | null>(null);

  /** Bumped after a save or a delete, to read the list again. */
  const [version, setVersion] = useState(0);
  const reload = () => setVersion((v) => v + 1);

  useEffect(() => {
    // The module is a workspace one: App mounts it only with a workspace active.
    if (workspaceId === null) return;
    // A switch before the answer arrives must not show one workspace's list under another.
    let stale = false;
    void (async () => {
      try {
        const listed = await dbmlListConnections(workspaceId);
        if (stale) return;
        setLoaded({ workspaceId, connections: listed });
        // The consoles left open last time come back with their text (DBB-009).
        void useDbBrowserStore.getState().restoreConsoles(listed.map((c) => c.id));
      } catch (e) {
        if (stale) return;
        setLoaded({ workspaceId, connections: [] });
        pushErrorToast(String(e));
      }
    })();
    return () => {
      stale = true;
    };
  }, [workspaceId, version]);

  const connections = loaded !== null && loaded.workspaceId === workspaceId ? loaded.connections : null;
  const create = () => {
    if (workspaceId !== null) setEditing(emptyDraft(workspaceId));
  };
  const createButton = (
    <Button variant="secondary" icon={Plus} disabled={workspaceId === null} onClick={create}>
      {t("dbml.db.add")}
    </Button>
  );

  return (
    <div className={`flex h-full flex-col overflow-hidden ${CARD}`}>
      <PanelHeader title="nav.module.dbconnections" icon={Cable} actions={createButton} />

      {connections === null ? (
        <SkeletonRows count={6} />
      ) : connections.length === 0 ? (
        <EmptyState icon={Cable} title={t("dbconn.empty")} subtitle={t("dbconn.emptyHint")} action={createButton} />
      ) : (
        <div className="flex min-h-0 flex-1">
          <aside aria-label={t("dbconn.list")} className="flex w-72 shrink-0 flex-col border-r border-[var(--cf-border)] pt-1.5">
            <DbExplorer
              connections={connections}
              editingId={editing?.id ?? null}
              workspaces={workspaces}
              workspaceId={loaded?.workspaceId ?? ""}
              onEdit={(connection) => setEditing(draftOf(connection))}
              onChanged={reload}
            />
          </aside>
          <BrowserTabs connections={connections} />
        </div>
      )}

      {editing !== null && (
        <ConnectionModal
          initial={editing}
          workspaces={workspaces}
          onSaved={reload}
          onDeleted={reload}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  );
}

/** The open tables and consoles, one tab each, with the connection each belongs to. */
function BrowserTabs({ connections }: { connections: DbmlConnection[] }) {
  const t = useT();
  const tabs = useDbBrowserStore((s) => s.tabs);
  const activeId = useDbBrowserStore((s) => s.activeId);
  const schemas = useDbBrowserStore((s) => s.schemas);
  const { activate, close } = useDbBrowserStore.getState();

  const byId = new Map(connections.map((c) => [c.id, c]));
  // Another workspace's tabs stay in the store, hidden, and come back with it.
  const visible = tabs.filter((tab) => byId.has(tab.connectionId));
  const active = visible.find((tab) => tab.id === activeId) ?? visible.at(-1) ?? null;
  const activeConnection = active ? byId.get(active.connectionId) : undefined;

  const label = (tab: DbTab) => {
    if (tab.kind === "console") {
      const name = byId.get(tab.connectionId)?.name ?? "";
      return tab.number > 1 ? t("dbb.console.tabNumbered", { number: tab.number, name }) : t("dbb.console.tab", { name });
    }
    return tableLabel(current(tab.history).table);
  };

  if (visible.length === 0) {
    return (
      <section className="flex min-w-0 flex-1">
        <EmptyState icon={Table2} title={t("dbb.tabs.emptyTitle")} subtitle={t("dbb.tabs.empty")} />
      </section>
    );
  }

  return (
    <section className="flex min-w-0 flex-1 flex-col">
      <div role="tablist" aria-label={t("dbb.tabs.label")} className="flex shrink-0 overflow-x-auto border-b border-[var(--cf-border)]">
        {visible.map((tab) => {
          const selected = tab.id === active?.id;
          const Icon = tab.kind === "console" ? SquareTerminal : Table2;
          return (
            <div
              key={tab.id}
              className={`group flex shrink-0 items-center border-r border-[var(--cf-border)] ${
                selected ? "bg-[var(--cf-surface-raised)]" : "hover:bg-overlay-hover"
              }`}
            >
              <button
                type="button"
                role="tab"
                aria-selected={selected}
                onClick={() => activate(tab.id)}
                className="cf-focusable flex items-center gap-1.5 py-1.5 pl-3 pr-1 text-ui text-[var(--cf-text)]"
              >
                <Icon size={13} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />
                <span className="max-w-48 truncate font-mono">{label(tab)}</span>
              </button>
              <button
                type="button"
                aria-label={t("dbb.tabs.close", { name: label(tab) })}
                onClick={() => close(tab.id)}
                className="cf-focusable mr-1 rounded p-0.5 text-[var(--cf-text-muted)] hover:bg-overlay-hover"
              >
                <X size={12} aria-hidden />
              </button>
            </div>
          );
        })}
      </div>
      {active && activeConnection ? (
        active.kind === "table" ? (
          <TableGrid
            key={active.id}
            tab={active}
            connection={activeConnection}
            schema={(() => {
              const state = schemas[active.connectionId];
              return state?.status === "ready" ? state.snapshot : null;
            })()}
          />
        ) : (
          <SqlConsole key={active.id} tab={active} connection={activeConnection} />
        )
      ) : null}
    </section>
  );
}
