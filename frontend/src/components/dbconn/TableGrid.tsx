import { useEffect, useState, type KeyboardEvent, type MouseEvent } from "react";
import {
  ArrowLeft,
  ArrowRight,
  Ban,
  ChevronLeft,
  ChevronRight,
  Copy,
  CornerDownRight,
  Hash,
  Link2,
  Lock,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  Trash2,
  X,
} from "lucide-react";
import { Button } from "../common/Button";
import { ContextMenu, type MenuItem } from "../common/ContextMenu";
import { IconButton } from "../common/IconButton";
import { TextField } from "../common/TextField";
import { ResultTable } from "./ResultTable";
import { ChangesPreviewModal } from "./ChangesPreviewModal";
import type { CellState, ResultColumn } from "./resultTableModel";
import { dbApplyChanges, dbBrowseRows, dbCountRows } from "../../lib/ipc/commands";
import { failureText } from "../../lib/dbbrowse/failureText";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { COPY_FORMATS, copyAs, type CopyFormat } from "../../lib/dbbrowse/copyAs";
import { follow, incomingRefs, outgoingRefs, referencing, tableLabel, type TableView } from "../../lib/dbbrowse/fkNav";
import { canGoBack, canGoForward, current } from "../../lib/dbbrowse/history";
import {
  NO_CHANGES,
  addInsert,
  changeCount,
  isEmpty,
  removeInsert,
  rowRecord,
  setCell,
  setInsertCell,
  shownValue,
  toChanges,
  toggleDelete,
  type Pending,
} from "../../lib/dbbrowse/pendingChanges";
import { chordLabel, eventToChord } from "../../lib/keys";
import { copyText } from "../../lib/ui/useCopy";
import { confirmAction } from "../../state/confirmStore";
import { useDbBrowserStore, type DbTab } from "../../state/dbBrowserStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import type { DbBrowseRequest, DbPage, DbmlConnection, DbmlSchemaSnapshot, DbmlSnapshotRef } from "../../types/domain";

const PAGE_SIZE = 200;

type TableTab = Extract<DbTab, { kind: "table" }>;

/** A value that belongs to one page: when the page changes, it reads as its default again. */
interface Keyed<T> {
  key: string;
  value: T;
}

function keyed<T>(state: Keyed<T> | null, key: string, fallback: T): T {
  return state !== null && state.key === key ? state.value : fallback;
}

/**
 * One table, as DBeaver's data editor shows it (26-db-browser.md):
 *
 * - rows a page at a time, numbered by their place in the result, with a count on demand (DBB-001);
 * - sorted by a header, filtered by a WHERE bar and by the filters a followed key leaves (DBB-010);
 * - a key's value is a link: its icon, or ⌘+click on the cell, opens the row it names in this tab,
 *   and ⌘[ / ⌘] walk back and forward;
 * - edits stay pending — marked, not written — until Save shows the SQL and runs it (DBB-007, DBB-008).
 *
 * What belongs to one page (the edits, the selection, a count) is kept with that page's key, so
 * moving to another page drops it without an effect to reset it.
 */
export function TableGrid({
  tab,
  connection,
  schema,
}: {
  tab: TableTab;
  connection: DbmlConnection;
  schema: DbmlSchemaSnapshot | null;
}) {
  const t = useT();
  const pushToast = useToastStore((s) => s.pushToast);
  const { navigate, update, goBack, goForward } = useDbBrowserStore.getState();

  const view = current(tab.history);
  const viewKey = JSON.stringify(view);

  const [offsetState, setOffsetState] = useState<Keyed<number> | null>(null);
  const offset = keyed(offsetState, viewKey, 0);
  const [reload, setReload] = useState({ n: 0, refreshSchema: false });
  const pageKey = `${viewKey}|${offset}|${reload.n}`;

  const request: DbBrowseRequest = {
    table: view.table,
    where: view.where,
    filters: view.filters,
    order_by: view.orderBy,
    limit: PAGE_SIZE,
    offset,
  };
  // `pageKey` is what decides a fetch; the request and the reload flag it stands for are read
  // through a ref, so a re-render that changes neither does not fetch again.
  const latest = useLatestRef({ request, refreshSchema: reload.refreshSchema });

  const [loaded, setLoaded] = useState<{ key: string; page: DbPage | null; error: unknown } | null>(null);
  useEffect(() => {
    let live = true;
    dbBrowseRows(connection.id, latest.current.request, latest.current.refreshSchema).then(
      (page) => live && setLoaded({ key: pageKey, page, error: null }),
      (error: unknown) => live && setLoaded({ key: pageKey, page: null, error }),
    );
    return () => {
      live = false;
    };
  }, [connection.id, pageKey, latest]);

  const loading = loaded?.key !== pageKey;
  // While the next page loads the last one stays on screen, dimmed, rather than flashing empty.
  const page = loaded?.page ?? null;

  const [pendingState, setPendingState] = useState<Keyed<Pending> | null>(null);
  const pending = keyed(pendingState, pageKey, NO_CHANGES);
  const setPending = (next: Pending) => setPendingState({ key: pageKey, value: next });

  const [selectionState, setSelectionState] = useState<Keyed<{ rows: Set<number>; anchor: number | null; cell: { row: number; column: number } | null }> | null>(null);
  const selection = keyed(selectionState, pageKey, { rows: new Set<number>(), anchor: null, cell: null });
  const setSelection = (next: typeof selection) => setSelectionState({ key: pageKey, value: next });

  const [editingState, setEditingState] = useState<Keyed<{ row: number; column: number; text: string }> | null>(null);
  const editing = keyed(editingState, pageKey, null);

  const countKey = `${connection.id}|${JSON.stringify({ t: view.table, w: view.where, f: view.filters })}|${reload.n}`;
  const [countState, setCountState] = useState<Keyed<number | "counting"> | null>(null);
  const count = keyed<number | "counting" | null>(countState, countKey, null);

  const [whereDraft, setWhereDraft] = useState<Keyed<string> | null>(null);
  const whereText = keyed(whereDraft, viewKey, view.where);

  const [menu, setMenu] = useState<{ x: number; y: number; row: number; column: number | null } | null>(null);
  const [preview, setPreview] = useState<string[] | null>(null);
  const [saving, setSaving] = useState(false);

  const shown = loaded !== null && !loading ? page : null;
  const loadedRows = shown?.rows.length ?? 0;
  const rowCount = loadedRows + (shown ? pending.inserts.length : 0);
  const refs = schema ? outgoingRefs(schema, view.table) : new Map<string, DbmlSnapshotRef>();
  const incoming = schema ? incomingRefs(schema, view.table) : [];

  const readOnly = connection.read_only || (shown?.read_only ?? false);
  const keyless = shown !== null && shown.key_columns.length === 0;
  const editable = shown !== null && !readOnly && !keyless;

  const columns: ResultColumn[] = (shown ?? page)?.columns.map((c) => ({ name: c.name, type: c.type, link: refs.has(c.name) })) ?? [];

  // ---- leaving this page --------------------------------------------------------------------

  /** Anything that loses pending edits asks first, as DBeaver does. */
  const guard = async (action: () => void) => {
    if (!isEmpty(pending) && !(await confirmAction(t("dbb.grid.discardConfirm", { count: changeCount(pending) }), true, t("dbconn.discard")))) {
      return;
    }
    action();
  };

  const go = (next: TableView) => void guard(() => navigate(tab.id, next));
  const change = (next: TableView) => void guard(() => update(tab.id, next));
  const refresh = () => void guard(() => setReload((r) => ({ n: r.n + 1, refreshSchema: true })));
  const moveTo = (nextOffset: number) => void guard(() => setOffsetState({ key: viewKey, value: Math.max(0, nextOffset) }));

  // ---- cells ----------------------------------------------------------------------------------

  const columnName = (c: number) => shown?.columns[c]?.name ?? "";

  const cellOf = (row: number, c: number): { value: string | null; state: CellState; placeholder?: string } => {
    if (!shown) return { value: null, state: "normal" };
    const name = columnName(c);
    if (row < loadedRows) {
      const changed = pending.edits[row] !== undefined && name in (pending.edits[row] ?? {});
      return { value: shownValue(pending, shown, row, name), state: changed ? "changed" : "normal" };
    }
    const insert = pending.inserts[row - loadedRows] ?? {};
    return name in insert ? { value: insert[name] ?? null, state: "inserted" } : { value: null, state: "inserted", placeholder: "DEFAULT" };
  };

  const rowStateOf = (row: number): CellState => {
    if (row >= loadedRows) return "inserted";
    return pending.deletes.includes(row) ? "deleted" : "normal";
  };

  const canEdit = (row: number, c: number) =>
    editable && (shown?.columns[c]?.editable ?? false) && !(row < loadedRows && pending.deletes.includes(row));

  const startEdit = (row: number, c: number) => {
    if (!canEdit(row, c)) return;
    setEditingState({ key: pageKey, value: { row, column: c, text: cellOf(row, c).value ?? "" } });
  };

  const writeCell = (row: number, c: number, value: string | null) => {
    if (!shown) return;
    const name = columnName(c);
    if (row < loadedRows) setPending(setCell(pending, row, name, value, rowRecord(shown, row)[name] ?? null));
    else setPending(setInsertCell(pending, row - loadedRows, name, value));
  };

  const commitEdit = () => {
    if (!editing) return;
    writeCell(editing.row, editing.column, editing.text);
    setEditingState(null);
  };

  const followCell = (row: number, c: number) => {
    if (!shown || row >= loadedRows) return;
    const ref = refs.get(columnName(c));
    const next = ref ? follow(ref, rowRecord(shown, row)) : null;
    if (next) go(next);
  };

  // ---- selection and copying ------------------------------------------------------------------

  const selectRow = (row: number, e: MouseEvent) => {
    const rows = new Set(e.metaKey || e.ctrlKey ? selection.rows : []);
    if (e.shiftKey && selection.anchor !== null) {
      const [from, to] = [Math.min(selection.anchor, row), Math.max(selection.anchor, row)];
      for (let r = from; r <= to; r++) rows.add(r);
    } else if (rows.has(row)) rows.delete(row);
    else rows.add(row);
    setSelection({ rows, anchor: e.shiftKey ? selection.anchor : row, cell: null });
  };

  const rowValues = (row: number) => columns.map((_, c) => cellOf(row, c).value);

  /** The rows a copy takes: the selection, else the row the menu was opened on. */
  const copyRows = (fallback: number | null) => {
    const rows = selection.rows.size > 0 ? [...selection.rows].sort((a, b) => a - b) : fallback === null ? [] : [fallback];
    return rows.map(rowValues);
  };

  const copy = (format: CopyFormat, fallback: number | null) => {
    const names = columns.map((c) => c.name);
    void copyText(copyAs(format, view.table, names, copyRows(fallback), connection.driver)).then(
      () => pushToast(t("dbb.copied"), "success"),
      (e: unknown) => pushErrorToast(String(e)),
    );
  };

  /** ⌘C: the selected rows as TSV, or the one selected cell's value. */
  const copySelection = () => {
    if (selection.rows.size > 0) return copy("tsv", null);
    if (selection.cell) {
      const value = cellOf(selection.cell.row, selection.cell.column).value;
      void copyText(value ?? "").then(() => pushToast(t("dbb.copied"), "success"), (e: unknown) => pushErrorToast(String(e)));
    }
  };

  // ---- saving ---------------------------------------------------------------------------------

  const save = async () => {
    if (!shown || isEmpty(pending) || saving) return;
    setSaving(true);
    try {
      const dry = await dbApplyChanges(connection.id, view.table, toChanges(pending, shown), true);
      setPreview(dry.statements);
    } catch (e) {
      pushErrorToast(failureText(e));
    } finally {
      setSaving(false);
    }
  };

  const confirmSave = async () => {
    if (!shown) return;
    setSaving(true);
    try {
      const done = await dbApplyChanges(connection.id, view.table, toChanges(pending, shown), false);
      setPreview(null);
      pushToast(t("dbb.grid.saved", { updated: done.updated, inserted: done.inserted, deleted: done.deleted }), "success");
      setPending(NO_CHANGES);
      setReload((r) => ({ n: r.n + 1, refreshSchema: false }));
    } catch (e) {
      pushErrorToast(failureText(e));
    } finally {
      setSaving(false);
    }
  };

  const deleteSelected = () => {
    let next = pending;
    const rows = selection.rows.size > 0 ? [...selection.rows] : selection.cell ? [selection.cell.row] : [];
    // New rows are dropped from the highest index down, so the lower indexes stay valid.
    for (const row of rows.sort((a, b) => b - a)) {
      next = row >= loadedRows ? removeInsert(next, row - loadedRows) : toggleDelete(next, row);
    }
    setPending(next);
    setSelection({ rows: new Set(), anchor: null, cell: null });
  };

  // ---- keys -----------------------------------------------------------------------------------

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const chord = eventToChord(e.nativeEvent);
    const typing = e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement;
    const handled = (() => {
      switch (chord) {
        case "Mod+[":
          if (canGoBack(tab.history)) void guard(() => goBack(tab.id));
          return true;
        case "Mod+]":
          if (canGoForward(tab.history)) void guard(() => goForward(tab.id));
          return true;
        case "Mod+S":
          void save();
          return true;
        case "F5":
          refresh();
          return true;
        case "Mod+C":
          if (typing) return false;
          copySelection();
          return true;
        case "Enter":
          if (typing || !selection.cell) return false;
          startEdit(selection.cell.row, selection.cell.column);
          return true;
        default:
          return false;
      }
    })();
    if (handled) {
      e.preventDefault();
      // The app's global shortcuts listen on the window; ⌘S here is this grid's save, not the editor's.
      e.stopPropagation();
    }
  };

  // ---- the context menu -----------------------------------------------------------------------

  const menuItems = (row: number, c: number | null): MenuItem[] => {
    const items: MenuItem[] = COPY_FORMATS.map((format) => ({
      label: t(`dbb.copy.${format}`),
      icon: Copy,
      onClick: () => copy(format, row),
    }));
    if (!shown) return items;
    const record = row < loadedRows ? rowRecord(shown, row) : null;

    if (c !== null && canEdit(row, c)) {
      items.push(
        { label: t("dbb.grid.edit"), icon: Pencil, onClick: () => startEdit(row, c), separated: true },
        { label: t("dbb.grid.setNull"), icon: Ban, onClick: () => writeCell(row, c, null) },
      );
    }
    if (c !== null && record) {
      const ref = refs.get(columnName(c));
      const next = ref ? follow(ref, record) : null;
      if (ref && next) {
        items.push({
          label: t("dbb.grid.goTo", { table: tableLabel({ schema: ref.to_schema, name: ref.to_table }) }),
          icon: Link2,
          onClick: () => go(next),
          separated: true,
        });
      }
    }
    if (record) {
      for (const [i, ref] of incoming.entries()) {
        const next = referencing(ref, record);
        items.push({
          label: t("dbb.grid.referencedBy", {
            table: tableLabel({ schema: ref.from_schema, name: ref.from_table }),
            columns: ref.from_columns.join(", "),
          }),
          icon: CornerDownRight,
          disabled: next === null,
          onClick: () => next && go(next),
          separated: i === 0,
        });
      }
    }
    if (editable) {
      const deleted = row < loadedRows && pending.deletes.includes(row);
      items.push({
        label: t(deleted ? "dbb.grid.undelete" : "dbb.grid.deleteRow"),
        icon: deleted ? RotateCcw : Trash2,
        danger: !deleted,
        separated: true,
        onClick: () => setPending(row < loadedRows ? toggleDelete(pending, row) : removeInsert(pending, row - loadedRows)),
      });
    }
    return items;
  };

  // ---- drawing --------------------------------------------------------------------------------

  const sort = view.orderBy[0] ?? null;
  const cycleSort = (column: string) => {
    const now = sort?.column === column ? sort : null;
    const orderBy = now === null ? [{ column, desc: false }] : now.desc ? [] : [{ column, desc: true }];
    change({ ...view, orderBy });
  };

  const error = loaded !== null && !loading && loaded.error !== null ? failureText(loaded.error) : null;
  const from = loadedRows === 0 ? 0 : offset + 1;
  const to = offset + loadedRows;

  return (
    <div className="flex min-h-0 flex-1 flex-col outline-none" tabIndex={-1} onKeyDown={onKeyDown}>
      <div className="flex flex-wrap items-center gap-1.5 border-b border-[var(--cf-border)] px-2 py-1.5">
        <IconButton
          label="dbb.grid.back"
          icon={ArrowLeft}
          shortcutLabel={chordLabel("Mod+[")}
          disabled={!canGoBack(tab.history)}
          onClick={() => void guard(() => goBack(tab.id))}
        />
        <IconButton
          label="dbb.grid.forward"
          icon={ArrowRight}
          shortcutLabel={chordLabel("Mod+]")}
          disabled={!canGoForward(tab.history)}
          onClick={() => void guard(() => goForward(tab.id))}
        />
        <span className="font-mono text-ui font-medium text-[var(--cf-text)]">{tableLabel(view.table)}</span>
        {view.filters.map((filter, i) => (
          <span
            key={`${filter.column}-${i}`}
            className="flex items-center gap-1 rounded-full bg-[var(--cf-accent-soft)] py-0.5 pl-2 pr-1 font-mono text-badge text-[var(--cf-text)]"
          >
            {filter.value === null ? `${filter.column} IS NULL` : `${filter.column} = ${filter.value}`}
            <button
              type="button"
              aria-label={t("dbb.grid.removeFilter", { column: filter.column })}
              onClick={() => change({ ...view, filters: view.filters.filter((_, j) => j !== i) })}
              className="cf-focusable rounded-full p-0.5 hover:bg-overlay-hover"
            >
              <X size={11} aria-hidden />
            </button>
          </span>
        ))}
        <form
          className="flex min-w-48 flex-1 items-center gap-1"
          onSubmit={(e) => {
            e.preventDefault();
            change({ ...view, where: whereText.trim() });
          }}
        >
          <span className="font-mono text-badge text-[var(--cf-text-muted)]">WHERE</span>
          <TextField
            look="compact"
            className="flex-1 font-mono"
            value={whereText}
            aria-label={t("dbb.grid.where")}
            placeholder={t("dbb.grid.wherePlaceholder")}
            onChange={(e) => setWhereDraft({ key: viewKey, value: e.target.value })}
          />
        </form>
        <IconButton label="dbb.grid.reload" icon={RefreshCw} shortcutLabel="F5" pending={loading && loaded !== null} onClick={refresh} />
      </div>

      {(readOnly || keyless || !isEmpty(pending) || editable) && (
        <div className="flex items-center gap-2 border-b border-[var(--cf-border)] px-2 py-1">
          {readOnly ? (
            <span className="flex items-center gap-1 text-badge text-[var(--cf-text-muted)]">
              <Lock size={12} aria-hidden />
              {t("dbb.grid.readOnly")}
            </span>
          ) : keyless ? (
            <span className="flex items-center gap-1 text-badge text-[var(--cf-text-muted)]">
              <Lock size={12} aria-hidden />
              {t("dbb.grid.noKey")}
            </span>
          ) : (
            <>
              <Button size="sm" variant="ghost" icon={Plus} onClick={() => setPending(addInsert(pending))}>
                {t("dbb.grid.addRow")}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                icon={Trash2}
                disabled={selection.rows.size === 0 && selection.cell === null}
                onClick={deleteSelected}
              >
                {t("dbb.grid.deleteRow")}
              </Button>
            </>
          )}
          {!isEmpty(pending) && (
            <div className="ml-auto flex items-center gap-2">
              <span className="text-badge text-[var(--cf-warning)]">{t("dbb.grid.pending", { count: changeCount(pending) })}</span>
              <Button size="sm" variant="secondary" onClick={() => setPending(NO_CHANGES)}>
                {t("dbconn.discard")}
              </Button>
              <Button size="sm" variant="primary" icon={Save} pending={saving} onClick={() => void save()}>
                {t("dbb.grid.save")}
              </Button>
            </div>
          )}
        </div>
      )}

      {error !== null ? (
        <p role="alert" className="m-3 rounded-md border border-[var(--cf-danger)]/40 bg-[var(--cf-danger)]/10 p-3 font-mono text-body text-[var(--cf-danger)]">
          {error}
        </p>
      ) : page === null ? (
        <p className="p-3 text-body text-[var(--cf-text-muted)]">{t("dbb.grid.loading")}</p>
      ) : (
        <div className={`flex min-h-0 flex-1 flex-col ${loading ? "opacity-60" : ""}`}>
          <ResultTable
            label={tableLabel(view.table)}
            columns={columns}
            rowCount={shown ? rowCount : page.rows.length}
            rowNumber={(row) => (row < loadedRows || !shown ? String(offset + row + 1) : "+")}
            cell={(row, c) => (shown ? cellOf(row, c) : { value: page.rows[row]?.[c] ?? null, state: "normal" })}
            rowState={rowStateOf}
            linkable={(row, c) => row < loadedRows && refs.has(columnName(c)) && !pending.deletes.includes(row)}
            selectedRows={selection.rows}
            selectedCell={selection.cell}
            sort={sort}
            editor={
              editing
                ? {
                    row: editing.row,
                    column: editing.column,
                    node: (
                      <TextField
                        look="compact"
                        autoFocus
                        className="h-full w-full rounded-none font-mono"
                        aria-label={t("dbb.grid.editing", { column: columnName(editing.column) })}
                        value={editing.text}
                        onChange={(e) => setEditingState({ key: pageKey, value: { ...editing, text: e.target.value } })}
                        onBlur={commitEdit}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") {
                            e.preventDefault();
                            e.stopPropagation();
                            commitEdit();
                          } else if (e.key === "Escape") {
                            e.preventDefault();
                            e.stopPropagation();
                            setEditingState(null);
                          }
                        }}
                      />
                    ),
                  }
                : null
            }
            onSort={cycleSort}
            onSelectRow={selectRow}
            onSelectCell={(row, column) => setSelection({ rows: new Set(), anchor: null, cell: { row, column } })}
            onFollow={followCell}
            onEdit={startEdit}
            onContextMenu={(row, column, x, y) => setMenu({ x, y, row, column })}
          />
        </div>
      )}

      <div className="flex items-center gap-2 border-t border-[var(--cf-border)] px-2 py-1 text-badge text-[var(--cf-text-muted)]">
        <IconButton label="dbb.grid.previous" icon={ChevronLeft} disabled={offset === 0 || loading} onClick={() => moveTo(offset - PAGE_SIZE)} />
        <span className="tabular-nums">{t("dbb.grid.range", { from, to })}</span>
        <IconButton label="dbb.grid.next" icon={ChevronRight} disabled={!shown?.has_more || loading} onClick={() => moveTo(offset + PAGE_SIZE)} />
        {count === null ? (
          <Button
            size="sm"
            variant="ghost"
            icon={Hash}
            onClick={() => {
              setCountState({ key: countKey, value: "counting" });
              dbCountRows(connection.id, request).then(
                (n) => setCountState({ key: countKey, value: n }),
                (e: unknown) => {
                  setCountState(null);
                  pushErrorToast(failureText(e));
                },
              );
            }}
          >
            {t("dbb.grid.count")}
          </Button>
        ) : (
          <span className="tabular-nums">{count === "counting" ? t("dbb.grid.counting") : t("dbb.grid.total", { count })}</span>
        )}
        <span className="ml-auto">{connection.name}</span>
      </div>

      {menu && <ContextMenu x={menu.x} y={menu.y} items={menuItems(menu.row, menu.column)} onClose={() => setMenu(null)} />}
      {preview && (
        <ChangesPreviewModal
          statements={preview}
          pending={saving}
          onCancel={() => setPreview(null)}
          onConfirm={() => void confirmSave()}
        />
      )}
    </div>
  );
}
