import { useState } from "react";
import {
  ArrowRightLeft,
  ChevronDown,
  ChevronRight,
  Copy,
  Database,
  Layers,
  Lock,
  MoreHorizontal,
  Pencil,
  RefreshCw,
  SquareTerminal,
  Table2,
  Trash2,
} from "lucide-react";
import { ContextMenu, type MenuItem } from "../common/ContextMenu";
import { IconButton } from "../common/IconButton";
import { TextField } from "../common/TextField";
import { failureText } from "../../lib/dbbrowse/failureText";
import { quote } from "../../lib/dbbrowse/sqlComplete";
import { DRIVERS, whereOf } from "../../lib/dbml/drivers";
import { copyText } from "../../lib/ui/useCopy";
import { useDbBrowserStore } from "../../state/dbBrowserStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import type { DbmlConnection, DbmlSnapshotTable, Workspace } from "../../types/domain";
import { deleteConnection, moveConnection } from "./connectionActions";
import { SchemaPickerModal } from "./SchemaPickerModal";
import { hasSchemas } from "./schemaPick";

type Menu = { x: number; y: number; items: MenuItem[] };

/**
 * The connections as a tree — connection → schema → table — as DataGrip's Database Explorer shows
 * them (26-db-browser.md DBB-009, DBB-013). Expanding a connection reads its schema from the
 * database the first time in a session, and ↻ reads it again. Schemas start folded; the filter shows
 * the tables whose name holds what is typed, in every expanded connection.
 *
 * A right-click — or the "…" button, for the keyboard — opens what can be done to a connection or a
 * table: consoles, choosing its schemas, moving to another workspace, deleting, copying names.
 *
 * Only the schemas the connection picked are read (DBB-015); a line under an expanded connection
 * says which, and opens the picker.
 */
export function DbExplorer({
  connections,
  editingId,
  workspaces,
  workspaceId,
  onEdit,
  onChanged,
}: {
  connections: DbmlConnection[];
  editingId: string | null;
  workspaces: Workspace[];
  workspaceId: string;
  onEdit: (connection: DbmlConnection) => void;
  /** After a move or a delete from the menu: the list is read again. */
  onChanged: () => void;
}) {
  const t = useT();
  const pushToast = useToastStore((s) => s.pushToast);
  const schemas = useDbBrowserStore((s) => s.schemas);
  const { loadSchema, openTable, openConsole } = useDbBrowserStore.getState();
  const [open, setOpen] = useState<Set<string>>(new Set());
  // Schemas start folded: a server's catalogue (IRIS lists dozens) is opened one schema at a time.
  const [openSchemas, setOpenSchemas] = useState<Set<string>>(new Set());
  const [filter, setFilter] = useState("");
  const [menu, setMenu] = useState<Menu | null>(null);
  const [picking, setPicking] = useState<DbmlConnection | null>(null);
  const needle = filter.trim().toLowerCase();

  const expand = (connection: DbmlConnection) => {
    if (open.has(connection.id)) return;
    setOpen(new Set(open).add(connection.id));
    if (schemas[connection.id] === undefined) void loadSchema(connection.id);
  };
  const toggle = (connection: DbmlConnection) => {
    if (!open.has(connection.id)) {
      expand(connection);
      return;
    }
    const next = new Set(open);
    next.delete(connection.id);
    setOpen(next);
  };
  const toggleSchema = (key: string) => {
    const next = new Set(openSchemas);
    if (next.has(key)) next.delete(key);
    else next.add(key);
    setOpenSchemas(next);
  };

  const copy = (text: string) =>
    void copyText(text).then(() => pushToast(t("dbb.copied"), "success"), (e: unknown) => pushErrorToast(String(e)));

  const connectionMenu = (connection: DbmlConnection): MenuItem[] => {
    const others = workspaces.filter((w) => w.id !== workspaceId);
    return [
      { label: t("dbb.explorer.console"), icon: SquareTerminal, onClick: () => openConsole(connection.id) },
      {
        label: t("dbb.explorer.refresh"),
        icon: RefreshCw,
        onClick: () => {
          expand(connection);
          void loadSchema(connection.id, true);
        },
      },
      ...(hasSchemas(connection.driver)
        ? [{ label: t("dbb.schemas.choose"), icon: Layers, onClick: () => setPicking(connection) }]
        : []),
      { label: t("dbb.explorer.edit"), icon: Pencil, onClick: () => onEdit(connection) },
      ...others.map((w, i) => ({
        label: t("dbb.explorer.moveTo", { workspace: w.name }),
        icon: ArrowRightLeft,
        separated: i === 0,
        onClick: () => void moveConnection(connection, w.id).then((moved) => moved && onChanged()),
      })),
      {
        label: t("dbml.db.delete"),
        icon: Trash2,
        danger: true,
        separated: true,
        onClick: () => void deleteConnection(connection).then((deleted) => deleted && onChanged()),
      },
    ];
  };

  const tableMenu = (connection: DbmlConnection, table: DbmlSnapshotTable): MenuItem[] => {
    const qualified = `${quote(table.schema, connection.driver)}.${quote(table.name, connection.driver)}`;
    const select = `SELECT * FROM ${qualified}`;
    return [
      { label: t("dbb.explorer.openTable"), icon: Table2, onClick: () => openTable(connection.id, { schema: table.schema, name: table.name }) },
      { label: t("dbb.explorer.consoleWithSelect"), icon: SquareTerminal, onClick: () => openConsole(connection.id, `${select};\n`) },
      { label: t("dbb.explorer.copyName"), icon: Copy, separated: true, onClick: () => copy(qualified) },
      { label: t("dbb.explorer.copySelect"), icon: Copy, onClick: () => copy(select) },
    ];
  };

  const openMenu = (x: number, y: number, items: MenuItem[]) => setMenu({ x, y, items });

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="px-1.5 pb-1.5">
        <TextField
          look="card"
          type="search"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          placeholder={t("dbb.explorer.filter")}
          aria-label={t("dbb.explorer.filter")}
        />
      </div>
      <ul role="tree" aria-label={t("dbconn.list")} className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-2">
        {connections.map((connection) => {
          const expanded = open.has(connection.id);
          const state = schemas[connection.id];
          const Chevron = expanded ? ChevronDown : ChevronRight;
          return (
            <li key={connection.id} role="treeitem" aria-expanded={expanded} aria-selected={editingId === connection.id}>
              <div
                onContextMenu={(e) => {
                  e.preventDefault();
                  openMenu(e.clientX, e.clientY, connectionMenu(connection));
                }}
                className={`group flex items-center gap-1 rounded-md pr-1 ${
                  editingId === connection.id ? "bg-[var(--cf-accent-soft)]" : "hover:bg-overlay-hover"
                }`}
              >
                <button
                  type="button"
                  onClick={() => toggle(connection)}
                  className="cf-focusable flex min-w-0 flex-1 items-center gap-1 px-1 py-1.5 text-left"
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
                <IconButton label="dbb.explorer.console" icon={SquareTerminal} onClick={() => openConsole(connection.id)} />
                <IconButton
                  label="dbb.explorer.refresh"
                  icon={RefreshCw}
                  pending={state?.status === "loading"}
                  onClick={() => {
                    expand(connection);
                    void loadSchema(connection.id, true);
                  }}
                />
                <IconButton
                  label="dbb.explorer.more"
                  icon={MoreHorizontal}
                  onClick={(e) => {
                    const box = e.currentTarget.getBoundingClientRect();
                    openMenu(box.left, box.bottom + 2, connectionMenu(connection));
                  }}
                />
              </div>

              {expanded && (
                <div role="group" className="ml-4 border-l border-[var(--cf-border)] pl-1">
                  {hasSchemas(connection.driver) && (
                    <button
                      type="button"
                      onClick={() => setPicking(connection)}
                      className="cf-focusable flex w-full items-center gap-1 rounded-md px-2 py-1 text-left text-badge text-[var(--cf-text-muted)] hover:bg-overlay-hover"
                    >
                      <Layers size={12} className="shrink-0" aria-hidden />
                      <span className="truncate">
                        {connection.schemas.length === 0
                          ? t("dbb.schemas.summaryAll")
                          : t("dbb.schemas.summary", { count: connection.schemas.length })}
                      </span>
                    </button>
                  )}
                  {state === undefined || state.status === "loading" ? (
                    <p className="px-2 py-1 text-badge text-[var(--cf-text-muted)]">{t("dbb.explorer.reading")}</p>
                  ) : state.status === "error" ? (
                    <p role="alert" className="px-2 py-1 text-badge text-[var(--cf-danger)]">
                      {failureText(state.error)}
                    </p>
                  ) : state.snapshot.tables.length === 0 ? (
                    <p className="px-2 py-1 text-badge text-[var(--cf-text-muted)]">{t("dbb.explorer.noTables")}</p>
                  ) : (
                    <SchemaGroups
                      groups={groupBySchema(state.snapshot.tables, needle)}
                      connectionId={connection.id}
                      filtering={needle !== ""}
                      openSchemas={openSchemas}
                      onToggleSchema={toggleSchema}
                      onOpen={(table) => openTable(connection.id, { schema: table.schema, name: table.name })}
                      onMenu={(table, x, y) => openMenu(x, y, tableMenu(connection, table))}
                    />
                  )}
                </div>
              )}
            </li>
          );
        })}
      </ul>
      {menu && <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => setMenu(null)} />}
      {picking && <SchemaPickerModal connection={picking} onSaved={onChanged} onClose={() => setPicking(null)} />}
    </div>
  );
}

/** One connection's schemas and their tables; while filtering, only the matches, unfolded. */
function SchemaGroups({
  groups,
  connectionId,
  filtering,
  openSchemas,
  onToggleSchema,
  onOpen,
  onMenu,
}: {
  groups: [string, DbmlSnapshotTable[]][];
  connectionId: string;
  filtering: boolean;
  openSchemas: Set<string>;
  onToggleSchema: (key: string) => void;
  onOpen: (table: DbmlSnapshotTable) => void;
  onMenu: (table: DbmlSnapshotTable, x: number, y: number) => void;
}) {
  const t = useT();
  if (groups.length === 0) return <p className="px-2 py-1 text-badge text-[var(--cf-text-muted)]">{t("dbb.explorer.noMatches")}</p>;

  return groups.map(([schema, tables]) => {
    const key = `${connectionId}/${schema}`;
    const schemaOpen = filtering || openSchemas.has(key);
    const list = (
      <ul role="group">
        {tables.map((table) => (
          <li key={table.name} role="treeitem" aria-selected={false}>
            <button
              type="button"
              onClick={() => onOpen(table)}
              onContextMenu={(e) => {
                e.preventDefault();
                onMenu(table, e.clientX, e.clientY);
              }}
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
    if (groups.length === 1 && !filtering) return <div key={key}>{list}</div>;
    const SchemaChevron = schemaOpen ? ChevronDown : ChevronRight;
    return (
      <div key={key} role="treeitem" aria-expanded={schemaOpen} aria-selected={false}>
        <button
          type="button"
          onClick={() => onToggleSchema(key)}
          disabled={filtering}
          className="cf-focusable flex w-full items-center gap-1 rounded-md px-1 py-1 text-left hover:bg-overlay-hover disabled:cursor-default"
        >
          <SchemaChevron size={13} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />
          <span className="truncate text-ui text-[var(--cf-text)]">{schema}</span>
          <span className="ml-auto text-badge text-[var(--cf-text-muted)]">{tables.length}</span>
        </button>
        {schemaOpen && <div className="ml-3">{list}</div>}
      </div>
    );
  });
}

/** Tables by schema, both in name order; with a needle, only the tables whose name holds it. */
function groupBySchema(tables: DbmlSnapshotTable[], needle: string): [string, DbmlSnapshotTable[]][] {
  const groups = new Map<string, DbmlSnapshotTable[]>();
  for (const table of tables) {
    if (needle !== "" && !table.name.toLowerCase().includes(needle)) continue;
    const list = groups.get(table.schema) ?? [];
    list.push(table);
    groups.set(table.schema, list);
  }
  return [...groups.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([schema, list]) => [schema, [...list].sort((a, b) => a.name.localeCompare(b.name))]);
}
