import { useState, type MouseEvent } from "react";
import { Copy, Lock, Play } from "lucide-react";
import { Editor, monaco, type OnMount } from "../../lib/monacoEditor";
import { Button } from "../common/Button";
import { ContextMenu } from "../common/ContextMenu";
import { ChangesPreviewModal } from "./ChangesPreviewModal";
import { ResultTable } from "./ResultTable";
import { dbRunSql } from "../../lib/ipc/commands";
import { failureText } from "../../lib/dbbrowse/failureText";
import { COPY_FORMATS, copyAs, type CopyFormat } from "../../lib/dbbrowse/copyAs";
import { chordLabel } from "../../lib/keys";
import { copyText } from "../../lib/ui/useCopy";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { useDbBrowserStore, type DbTab } from "../../state/dbBrowserStore";
import { useT } from "../../state/languageStore";
import { useThemeStore } from "../../state/themeStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import type { DbConsoleResult, DbmlConnection } from "../../types/domain";

type ConsoleTab = Extract<DbTab, { kind: "console" }>;

/**
 * A SQL console on one connection, as DataGrip's query console (26-db-browser.md DBB-006).
 *
 * ⌘↵ runs the selection, or the whole text. A script that only reads runs at once; one that writes
 * comes back listing its statements, and runs — in one transaction — only once confirmed. A
 * read-only connection refuses any write outright. The last result set is shown, read-only.
 */
export function SqlConsole({ tab, connection }: { tab: ConsoleTab; connection: DbmlConnection }) {
  const t = useT();
  const pushToast = useToastStore((s) => s.pushToast);
  const monacoTheme = useThemeStore((s) => s.monacoTheme);
  const setSql = useDbBrowserStore((s) => s.setSql);

  const [editor, setEditor] = useState<Parameters<OnMount>[0] | null>(null);
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<DbConsoleResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [asking, setAsking] = useState<{ sql: string; statements: string[] } | null>(null);
  const [selectedRows, setSelectedRows] = useState<Set<number>>(new Set());
  const [menu, setMenu] = useState<{ x: number; y: number; row: number } | null>(null);

  /** The selection when there is one, as DataGrip runs it; otherwise everything. */
  const scriptToRun = (): string => {
    const selection = editor?.getSelection();
    const model = editor?.getModel();
    if (selection && model && !selection.isEmpty()) return model.getValueInRange(selection);
    return tab.sql;
  };

  const run = async (sql: string, confirmed: boolean) => {
    if (sql.trim() === "" || running) return;
    setRunning(true);
    setError(null);
    try {
      const answer = await dbRunSql(connection.id, sql, confirmed);
      if (answer.refused === "read_only") {
        setError(t("dbb.console.refusedReadOnly"));
      } else if (answer.needs_confirmation) {
        setAsking({ sql, statements: answer.statements.map((s) => s.text) });
      } else {
        setAsking(null);
        setResult(answer);
        setSelectedRows(new Set());
      }
    } catch (e) {
      setAsking(null);
      setError(failureText(e));
    } finally {
      setRunning(false);
    }
  };

  // Monaco keeps the command it was given at mount; this reads the latest `run` and text when it fires.
  const runLatest = useLatestRef(() => void run(scriptToRun(), false));
  const onMount: OnMount = (instance) => {
    setEditor(instance);
    instance.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => runLatest.current());
  };

  const columns = result?.columns.map((c) => ({ name: c.name, type: c.type })) ?? [];

  const copy = (format: CopyFormat, row: number) => {
    if (!result) return;
    const rows = selectedRows.size > 0 ? [...selectedRows].sort((a, b) => a - b) : [row];
    const text = copyAs(format, { schema: "", name: "result" }, columns.map((c) => c.name), rows.map((r) => result.rows[r] ?? []), connection.driver);
    void copyText(text).then(() => pushToast(t("dbb.copied"), "success"), (e: unknown) => pushErrorToast(String(e)));
  };

  const selectRow = (row: number, e: MouseEvent) => {
    const next = new Set(e.metaKey || e.ctrlKey ? selectedRows : []);
    if (next.has(row)) next.delete(row);
    else next.add(row);
    setSelectedRows(next);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-2 border-b border-[var(--cf-border)] px-2 py-1.5">
        <Button size="sm" variant="primary" icon={Play} pending={running} onClick={() => void run(scriptToRun(), false)}>
          {t("dbb.console.run")} <span className="opacity-70">{chordLabel("Mod+Enter")}</span>
        </Button>
        {connection.read_only && (
          <span className="flex items-center gap-1 text-badge text-[var(--cf-text-muted)]">
            <Lock size={12} aria-hidden />
            {t("dbb.console.readOnlyHint")}
          </span>
        )}
        <span className="ml-auto text-badge text-[var(--cf-text-muted)]">{connection.name}</span>
      </div>

      <div className="h-48 shrink-0 border-b border-[var(--cf-border)]">
        <Editor
          height="100%"
          language="sql"
          value={tab.sql}
          theme={monacoTheme}
          onChange={(next) => setSql(tab.id, next ?? "")}
          onMount={onMount}
          options={{
            minimap: { enabled: false },
            fontSize: 13,
            scrollBeyondLastLine: false,
            automaticLayout: true,
            wordWrap: "on",
            scrollbar: { verticalScrollbarSize: 8, horizontalScrollbarSize: 8 },
          }}
        />
      </div>

      {error !== null && (
        <p role="alert" className="m-2 whitespace-pre-wrap rounded-md border border-[var(--cf-danger)]/40 bg-[var(--cf-danger)]/10 p-2 font-mono text-body text-[var(--cf-danger)]">
          {error}
        </p>
      )}

      {result && (
        <>
          {result.columns.length > 0 ? (
            <ResultTable
              label={t("dbb.console.result")}
              columns={columns}
              rowCount={result.rows.length}
              rowNumber={(row) => String(row + 1)}
              cell={(row, c) => ({ value: result.rows[row]?.[c] ?? null, state: "normal" })}
              selectedRows={selectedRows}
              selectedCell={null}
              onSelectRow={selectRow}
              onSelectCell={() => setSelectedRows(new Set())}
              onContextMenu={(row, _column, x, y) => setMenu({ x, y, row })}
            />
          ) : (
            <div className="flex-1" />
          )}
          <div className="flex items-center gap-3 border-t border-[var(--cf-border)] px-2 py-1 text-badge text-[var(--cf-text-muted)]">
            <span>{t("dbb.console.executed", { count: result.executed })}</span>
            {result.columns.length > 0 && <span className="tabular-nums">{t("dbb.console.rows", { count: result.rows.length })}</span>}
            {result.truncated && <span className="text-[var(--cf-warning)]">{t("dbb.console.truncated", { count: result.rows.length })}</span>}
            {result.affected > 0 && <span className="tabular-nums">{t("dbb.console.affected", { count: result.affected })}</span>}
            <span className="ml-auto tabular-nums">{result.elapsed_ms} ms</span>
          </div>
        </>
      )}

      {menu && result && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          items={COPY_FORMATS.map((format) => ({ label: t(`dbb.copy.${format}`), icon: Copy, onClick: () => copy(format, menu.row) }))}
          onClose={() => setMenu(null)}
        />
      )}

      {asking && (
        <ChangesPreviewModal
          title="dbb.console.confirmTitle"
          confirmLabel="dbb.console.run"
          statements={asking.statements}
          pending={running}
          onCancel={() => setAsking(null)}
          onConfirm={() => void run(asking.sql, true)}
        />
      )}
    </div>
  );
}
