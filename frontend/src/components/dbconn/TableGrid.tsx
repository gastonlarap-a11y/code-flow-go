import { useEffect, useState, type KeyboardEvent } from "react";
import { ArrowLeft, ArrowRight, ChevronLeft, ChevronRight, Hash, RefreshCw, X } from "lucide-react";
import { Button } from "../common/Button";
import { IconButton } from "../common/IconButton";
import { TextField } from "../common/TextField";
import { EditableRows } from "./EditableRows";
import { keyed, type Keyed } from "./resultTableModel";
import { dbBrowseRows, dbCountRows } from "../../lib/ipc/commands";
import { editBlockNote, foreignSourceOf } from "../../lib/dbbrowse/editBlock";
import { failureText } from "../../lib/dbbrowse/failureText";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { tableLabel, type TableView } from "../../lib/dbbrowse/fkNav";
import { NO_CHANGES, changeCount, isEmpty, type Pending } from "../../lib/dbbrowse/pendingChanges";
import { chordLabel, eventToChord } from "../../lib/keys";
import { confirmAction } from "../../state/confirmStore";
import { canGoBack, canGoForward, current } from "../../lib/dbbrowse/history";
import { useDbBrowserStore, type DbTab } from "../../state/dbBrowserStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";
import type { DbBrowseRequest, DbPage, DbmlConnection, DbmlSchemaSnapshot } from "../../types/domain";

const PAGE_SIZE = 200;

type TableTab = Extract<DbTab, { kind: "table" }>;

/** A table tab: a `TableBrowser` whose history is the tab's, in the store. */
export function TableGrid({ tab, connection, schema }: { tab: TableTab; connection: DbmlConnection; schema: DbmlSchemaSnapshot | null }) {
  const { navigate, update, goBack, goForward, openTable } = useDbBrowserStore.getState();
  return (
    <TableBrowser
      connection={connection}
      schema={schema}
      view={current(tab.history)}
      canGoBack={canGoBack(tab.history)}
      canGoForward={canGoForward(tab.history)}
      onNavigate={(view) => navigate(tab.id, view)}
      onUpdate={(view) => update(tab.id, view)}
      onBack={() => goBack(tab.id)}
      onForward={() => goForward(tab.id)}
      onOpenInNewTab={(view) => openTable(connection.id, view.table, view)}
    />
  );
}

/**
 * One table, as DBeaver's data editor shows it (26-db-browser.md):
 *
 * - rows a page at a time, numbered by their place in the result, with a count on demand (DBB-001);
 * - sorted by a header, filtered by a WHERE bar and by the filters a followed key leaves (DBB-010);
 * - a key's value is a link: its icon, or ⌘+click on the cell, opens the row it names in place, and
 *   ⌘[ / ⌘] walk back and forward;
 * - edits stay pending — marked, not written — until Save shows the SQL and runs it (DBB-007, DBB-008).
 *
 * Where it is and where it has been belong to the caller: a table tab keeps that history in the
 * store, and a console keeps its own, whose first step is the console's result (DBB-010).
 *
 * What belongs to one page (the edits, a count, the WHERE being typed) is kept with that page's key,
 * so moving to another page drops it without an effect to reset it.
 */
export function TableBrowser({
  connection,
  schema,
  view,
  canGoBack,
  canGoForward,
  onNavigate,
  onUpdate,
  onBack,
  onForward,
  onOpenInNewTab,
}: {
  connection: DbmlConnection;
  schema: DbmlSchemaSnapshot | null;
  view: TableView;
  canGoBack: boolean;
  canGoForward: boolean;
  /** A new step: a key followed. */
  onNavigate: (view: TableView) => void;
  /** The same step, changed: a filter or a sort. */
  onUpdate: (view: TableView) => void;
  onBack: () => void;
  onForward: () => void;
  onOpenInNewTab: (view: TableView) => void;
}) {
  const t = useT();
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
  const shown = loaded !== null && !loading ? page : null;
  const loadedRows = shown?.rows.length ?? 0;

  const [pendingState, setPendingState] = useState<Keyed<Pending> | null>(null);
  const pending = keyed(pendingState, pageKey, NO_CHANGES);

  const countKey = `${connection.id}|${JSON.stringify({ t: view.table, w: view.where, f: view.filters })}|${reload.n}`;
  const [countState, setCountState] = useState<Keyed<number | "counting"> | null>(null);
  const count = keyed<number | "counting" | null>(countState, countKey, null);

  const [whereDraft, setWhereDraft] = useState<Keyed<string> | null>(null);
  const whereText = keyed(whereDraft, viewKey, view.where);

  // The connection's own mark first, then why the page says its rows cannot be edited.
  const readOnlyNote =
    connection.read_only || (shown?.read_only ?? false)
      ? t("dbb.grid.readOnly")
      : shown
        ? editBlockNote(t, shown.read_only_reason, foreignSourceOf(schema, view.table))
        : null;

  // ---- leaving this page --------------------------------------------------------------------

  /** Anything that loses pending edits asks first, as DBeaver does. */
  const guard = async (action: () => void) => {
    if (!isEmpty(pending) && !(await confirmAction(t("dbb.grid.discardConfirm", { count: changeCount(pending) }), true, t("dbconn.discard")))) {
      return;
    }
    action();
  };

  const go = (next: TableView) => void guard(() => onNavigate(next));
  const change = (next: TableView) => void guard(() => onUpdate(next));
  const refresh = () => void guard(() => setReload((r) => ({ n: r.n + 1, refreshSchema: true })));
  const moveTo = (nextOffset: number) => void guard(() => setOffsetState({ key: viewKey, value: Math.max(0, nextOffset) }));

  // ---- keys -----------------------------------------------------------------------------------

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const handled = (() => {
      switch (eventToChord(e.nativeEvent)) {
        case "Mod+[":
          if (canGoBack) void guard(onBack);
          return true;
        case "Mod+]":
          if (canGoForward) void guard(onForward);
          return true;
        case "F5":
          refresh();
          return true;
        default:
          return false;
      }
    })();
    if (handled) {
      e.preventDefault();
      e.stopPropagation();
    }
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
          disabled={!canGoBack}
          onClick={() => void guard(onBack)}
        />
        <IconButton
          label="dbb.grid.forward"
          icon={ArrowRight}
          shortcutLabel={chordLabel("Mod+]")}
          disabled={!canGoForward}
          onClick={() => void guard(onForward)}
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

      {error !== null ? (
        <p role="alert" className="m-3 rounded-md border border-[var(--cf-danger)]/40 bg-[var(--cf-danger)]/10 p-3 font-mono text-body text-[var(--cf-danger)]">
          {error}
        </p>
      ) : page === null ? (
        <p className="p-3 text-body text-[var(--cf-text-muted)]">{t("dbb.grid.loading")}</p>
      ) : (
        <EditableRows
          connection={connection}
          schema={schema}
          table={view.table}
          label={tableLabel(view.table)}
          shown={shown}
          drawn={shown ?? page}
          dimmed={loading}
          pageKey={pageKey}
          pending={pending}
          onPendingChange={(next) => setPendingState({ key: pageKey, value: next })}
          rowNumber={(row) => String(offset + row + 1)}
          readOnlyNote={readOnlyNote}
          sort={sort}
          onSort={cycleSort}
          onGo={go}
          onOpenInNewTab={onOpenInNewTab}
          onSaved={() => setReload((r) => ({ n: r.n + 1, refreshSchema: false }))}
        />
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

    </div>
  );
}
