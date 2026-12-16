import { useState } from "react";
import { ChevronDown, ChevronRight, Database, Lock, Pencil, RefreshCw, SquareTerminal, Table2 } from "lucide-react";
import { IconButton } from "../common/IconButton";
import { failureText } from "../../lib/dbbrowse/failureText";
import { DRIVERS, whereOf } from "../../lib/dbml/drivers";
import { useDbBrowserStore } from "../../state/dbBrowserStore";
import { useT } from "../../state/languageStore";
import type { DbmlConnection, DbmlSnapshotTable } from "../../types/domain";

/**
 * The connections as a tree — connection → schema → table — as DataGrip's Database Explorer shows
 * them (26-db-browser.md DBB-009). Expanding a connection reads its schema from the database every
 * time it has not been read in this session, and ↻ reads it again: nothing is kept between starts.
 */
export function DbExplorer({
  connections,
  editingId,
  disabled,
  onEdit,
}: {
  connections: DbmlConnection[];
  editingId: string | null;
  disabled: boolean;
  onEdit: (connection: DbmlConnection) => void;
}) {
  const t = useT();
  const schemas = useDbBrowserStore((s) => s.schemas);
  const { loadSchema, openTable, openConsole } = useDbBrowserStore.getState();
  const [open, setOpen] = useState<Set<string>>(new Set());
  // Schemas start folded: a server's catalogue (IRIS lists dozens) is opened one schema at a time.
  const [openSchemas, setOpenSchemas] = useState<Set<string>>(new Set());

  const toggle = (connection: DbmlConnection) => {
    const next = new Set(open);
    if (next.has(connection.id)) next.delete(connection.id);
    else {
      next.add(connection.id);
      if (schemas[connection.id] === undefined) void loadSchema(connection.id);
    }
    setOpen(next);
  };

  const toggleSchema = (key: string) => {
    const next = new Set(openSchemas);
    if (next.has(key)) next.delete(key);
    else next.add(key);
    setOpenSchemas(next);
  };

  return (
    <ul role="tree" aria-label={t("dbconn.list")} className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-2">
      {connections.map((connection) => {
        const expanded = open.has(connection.id);
        const state = schemas[connection.id];
        const Chevron = expanded ? ChevronDown : ChevronRight;
        return (
          <li key={connection.id} role="treeitem" aria-expanded={expanded} aria-selected={editingId === connection.id}>
            <div
              className={`group flex items-center gap-1 rounded-md pr-1 ${
                editingId === connection.id ? "bg-[var(--cf-accent-soft)]" : "hover:bg-overlay-hover"
              }`}
            >
              <button
                type="button"
                disabled={disabled}
                onClick={() => toggle(connection)}
                className="cf-focusable flex min-w-0 flex-1 items-center gap-1 px-1 py-1.5 text-left disabled:opacity-60"
              >
                <Chevron size={14} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />
                <Database size={14} className="shrink-0 text-[var(--cf-accent)]" aria-hidden />
                <span className="flex min-w-0 flex-col">
                  <span className="flex items-center gap-1 truncate text-ui font-medium text-[var(--cf-text)]">
                    {connection.name}
                    {connection.read_only && <Lock size={11} className="shrink-0 text-[var(--cf-text-muted)]" aria-label={t("dbb.readOnly")} />}
                  </span>
                  <span className="truncate text-badge text-[var(--cf-text-muted)]">
                    {t(DRIVERS[connection.driver].label)} · {whereOf(connection)}
                  </span>
                </span>
              </button>
              <IconButton label="dbb.explorer.console" icon={SquareTerminal} disabled={disabled} onClick={() => openConsole(connection.id)} />
              <IconButton
                label="dbb.explorer.refresh"
                icon={RefreshCw}
                disabled={disabled}
                pending={state?.status === "loading"}
                onClick={() => {
                  if (!expanded) setOpen(new Set(open).add(connection.id));
                  void loadSchema(connection.id);
                }}
              />
              <IconButton label="dbb.explorer.edit" icon={Pencil} disabled={disabled} onClick={() => onEdit(connection)} />
            </div>

            {expanded && (
              <div role="group" className="ml-4 border-l border-[var(--cf-border)] pl-1">
                {state === undefined || state.status === "loading" ? (
                  <p className="px-2 py-1 text-badge text-[var(--cf-text-muted)]">{t("dbb.explorer.reading")}</p>
                ) : state.status === "error" ? (
                  <p role="alert" className="px-2 py-1 text-badge text-[var(--cf-danger)]">
                    {failureText(state.error)}
                  </p>
                ) : state.snapshot.tables.length === 0 ? (
                  <p className="px-2 py-1 text-badge text-[var(--cf-text-muted)]">{t("dbb.explorer.noTables")}</p>
                ) : (
                  groupBySchema(state.snapshot.tables).map(([schema, tables], _, groups) => {
                    const key = `${connection.id}/${schema}`;
                    const schemaOpen = openSchemas.has(key);
                    const list = (
                      <ul role="group">
                        {tables.map((table) => (
                          <li key={table.name} role="treeitem" aria-selected={false}>
                            <button
                              type="button"
                              onClick={() => openTable(connection.id, { schema: table.schema, name: table.name })}
                              className="cf-focusable flex w-full items-center gap-1.5 rounded-md px-2 py-1 text-left hover:bg-overlay-hover"
                            >
                              <Table2 size={13} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />
                              <span className="truncate font-mono text-ui text-[var(--cf-text)]">{table.name}</span>
                            </button>
                          </li>
                        ))}
                      </ul>
                    );
                    // One schema (SQLite, a MySQL database) needs no level of its own.
                    if (groups.length === 1) return <div key={key}>{list}</div>;
                    const SchemaChevron = schemaOpen ? ChevronDown : ChevronRight;
                    return (
                      <div key={key} role="treeitem" aria-expanded={schemaOpen} aria-selected={false}>
                        <button
                          type="button"
                          onClick={() => toggleSchema(key)}
                          className="cf-focusable flex w-full items-center gap-1 rounded-md px-1 py-1 text-left hover:bg-overlay-hover"
                        >
                          <SchemaChevron size={13} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />
                          <span className="truncate text-ui text-[var(--cf-text)]">{schema}</span>
                          <span className="ml-auto text-badge text-[var(--cf-text-muted)]">{tables.length}</span>
                        </button>
                        {schemaOpen && <div className="ml-3">{list}</div>}
                      </div>
                    );
                  })
                )}
              </div>
            )}
          </li>
        );
      })}
    </ul>
  );
}

/** Tables by schema, both in name order. */
function groupBySchema(tables: DbmlSnapshotTable[]): [string, DbmlSnapshotTable[]][] {
  const groups = new Map<string, DbmlSnapshotTable[]>();
  for (const table of tables) {
    const list = groups.get(table.schema) ?? [];
    list.push(table);
    groups.set(table.schema, list);
  }
  return [...groups.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([schema, list]) => [schema, [...list].sort((a, b) => a.name.localeCompare(b.name))]);
}
