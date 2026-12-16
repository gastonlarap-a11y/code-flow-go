import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { ArrowLeft, ArrowRight, Database, FastForward, Lock, Play } from "lucide-react";
import { Editor, monaco, OVERFLOW_SAFE_OPTIONS, type OnMount } from "../../lib/monacoEditor";
import { Button } from "../common/Button";
import { IconButton } from "../common/IconButton";
import { ResizeHandle } from "../common/ResizeHandle";
import { ChangesPreviewModal } from "./ChangesPreviewModal";
import { EditableRows } from "./EditableRows";
import { TableBrowser } from "./TableGrid";
import { attachCompletion } from "./sqlCompletion";
import { dbRunSql } from "../../lib/ipc/commands";
import { failureText } from "../../lib/dbbrowse/failureText";
import { type TableView } from "../../lib/dbbrowse/fkNav";
import { back, canGoBack, canGoForward, current, forward, push, replace, startHistory, type History } from "../../lib/dbbrowse/history";
import { NO_CHANGES, changeCount, isEmpty, type Pending } from "../../lib/dbbrowse/pendingChanges";
import { statementAt } from "../../lib/dbbrowse/sqlLex";
import { DRIVERS, whereOf } from "../../lib/dbml/drivers";
import { chordLabel, eventToChord } from "../../lib/keys";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { confirmAction } from "../../state/confirmStore";
import { useDbBrowserStore, type DbTab } from "../../state/dbBrowserStore";
import { useT } from "../../state/languageStore";
import { useThemeStore } from "../../state/themeStore";
import type { DbConsoleResult, DbPage, DbmlConnection } from "../../types/domain";

type ConsoleTab = Extract<DbTab, { kind: "console" }>;

/** One line of the Output pane: what ran, when, and how it went. */
interface LogEntry {
  id: number;
  at: string;
  sql: string;
  ok: boolean;
  message: string;
}

const RUN = "Mod+Enter";
const RUN_ALL = "Mod+Shift+Enter";

/**
 * One step of the result panel's history, as DBeaver keeps one for a result (DBB-010): the result of
 * the query, then each table a key led to. Going back to the first shows the result already read.
 */
type ResultStep = { kind: "result" } | { kind: "table"; view: TableView };

const FIRST_STEP: History<ResultStep> = startHistory<ResultStep>({ kind: "result" });

/**
 * A SQL console on one connection, laid out as DataGrip's query console (26-db-browser.md DBB-006,
 * DBB-013, DBB-014): the editor takes the room, the results sit in a panel below it that can be
 * resized, and an Output pane logs every run.
 *
 * ⌘↵ runs the statement at the caret, or the selection; ⇧⌘↵ runs the whole text. A script that only
 * reads runs at once; one that writes comes back listing its statements, and runs — in one
 * transaction — only once confirmed. A read-only connection refuses any write outright. The editor
 * completes table and column names from the schema the explorer read.
 */
export function SqlConsole({ tab, connection }: { tab: ConsoleTab; connection: DbmlConnection }) {
  const t = useT();
  const monacoTheme = useThemeStore((s) => s.monacoTheme);
  const setSql = useDbBrowserStore((s) => s.setSql);
  const schema = useDbBrowserStore((s) => s.schemas[connection.id]);
  const resultsHeight = useDbBrowserStore((s) => s.resultsHeight);
  const setResultsHeight = useDbBrowserStore((s) => s.setResultsHeight);

  const [editor, setEditor] = useState<Parameters<OnMount>[0] | null>(null);
  const [running, setRunning] = useState(false);
  // `run` numbers each result, so what belongs to one (its pending edits) is dropped with it.
  const [result, setResult] = useState<{ answer: DbConsoleResult; sql: string; run: number } | null>(null);
  const [steps, setSteps] = useState<History<ResultStep>>(FIRST_STEP);
  const [pending, setPending] = useState<Pending>(NO_CHANGES);
  const [log, setLog] = useState<LogEntry[]>([]);
  const [pane, setPane] = useState<"result" | "output">("result");
  const [asking, setAsking] = useState<{ sql: string; statements: string[] } | null>(null);
  const logIds = useRef(0);
  const runs = useRef(0);

  // Completion reads the schema the explorer reads; a console opened before the tree was expanded
  // asks for it, once.
  useEffect(() => {
    if (useDbBrowserStore.getState().schemas[connection.id] === undefined) {
      void useDbBrowserStore.getState().loadSchema(connection.id);
    }
  }, [connection.id]);

  useEffect(() => {
    const model = editor?.getModel();
    if (!editor || !model) return;
    const detach = attachCompletion(model, connection.id, connection.driver);

    // The statement ⌘↵ would run, marked as the caret moves — what DataGrip shades.
    const marks = editor.createDecorationsCollection();
    const mark = () => {
      const position = editor.getPosition();
      if (!position) return;
      const statement = statementAt(model.getValue(), model.getOffsetAt(position), connection.driver);
      if (!statement) {
        marks.clear();
        return;
      }
      const from = model.getPositionAt(statement.start);
      const to = model.getPositionAt(statement.end);
      marks.set([
        {
          range: new monaco.Range(from.lineNumber, 1, to.lineNumber, 1),
          options: { isWholeLine: true, className: "cf-sql-current-statement" },
        },
      ]);
    };
    mark();
    const moved = editor.onDidChangeCursorPosition(mark);
    const changed = model.onDidChangeContent(mark);
    return () => {
      moved.dispose();
      changed.dispose();
      marks.clear();
      detach();
    };
  }, [editor, connection.id, connection.driver]);

  /** The selection when there is one, else the statement at the caret, as DataGrip runs it. */
  const statementToRun = (): string => {
    const selection = editor?.getSelection();
    const model = editor?.getModel();
    if (selection && model && !selection.isEmpty()) return model.getValueInRange(selection);
    const position = editor?.getPosition();
    if (!model || !position) return tab.sql;
    return statementAt(model.getValue(), model.getOffsetAt(position), connection.driver)?.text ?? "";
  };

  const addLog = (sql: string, ok: boolean, message: string) => {
    const at = new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit", hourCycle: "h23" });
    const oneLine = sql.replace(/\s+/g, " ").trim();
    const entry = { id: ++logIds.current, at, sql: oneLine.length > 120 ? `${oneLine.slice(0, 117)}…` : oneLine, ok, message };
    setLog((previous) => [...previous, entry].slice(-200));
  };

  /** Anything that would drop the result's pending edits asks first, as the table does (DBB-007). */
  const keepsEdits = async () =>
    isEmpty(pending) || (await confirmAction(t("dbb.grid.discardConfirm", { count: changeCount(pending) }), true, t("dbconn.discard")));

  /** Runs what the person asked for; a new result replaces the one being edited, so that asks first. */
  const run = async (sql: string, confirmed: boolean) => {
    if (sql.trim() === "" || running) return;
    if (!confirmed && !(await keepsEdits())) return;
    await execute(sql, confirmed);
  };

  const execute = async (sql: string, confirmed: boolean) => {
    setRunning(true);
    try {
      const answer = await dbRunSql(connection.id, sql, confirmed);
      if (answer.refused === "read_only") {
        addLog(sql, false, t("dbb.console.refusedReadOnly"));
        setPane("output");
      } else if (answer.needs_confirmation) {
        setAsking({ sql, statements: answer.statements.map((s) => s.text) });
      } else {
        setAsking(null);
        setResult({ answer, sql, run: ++runs.current });
        setSteps(FIRST_STEP);
        setPending(NO_CHANGES);
        const parts = [t("dbb.console.executed", { count: answer.executed })];
        if (answer.columns.length > 0) parts.push(t("dbb.console.rows", { count: answer.rows.length }));
        if (answer.affected > 0) parts.push(t("dbb.console.affected", { count: answer.affected }));
        addLog(sql, true, `${parts.join(" · ")} · ${answer.elapsed_ms} ms`);
        setPane(answer.columns.length > 0 ? "result" : "output");
        // A confirmed script may have created or altered a table: the tree and completion read again.
        if (confirmed) void useDbBrowserStore.getState().loadSchema(connection.id, true);
      }
    } catch (e) {
      setAsking(null);
      addLog(sql, false, failureText(e));
      setPane("output");
    } finally {
      setRunning(false);
    }
  };

  // Monaco keeps the commands it was given at mount; these read the latest state when they fire.
  const runStatement = useLatestRef(() => void run(statementToRun(), false));
  const runAll = useLatestRef(() => void run(tab.sql, false));
  const onMount: OnMount = (instance) => {
    setEditor(instance);
    // A console opened from the tree's menu is typed into next, as in DataGrip: caret at the end.
    const model = instance.getModel();
    if (model) instance.setPosition(model.getPositionAt(model.getValueLength()));
    instance.focus();
    instance.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyCode.Enter, () => runStatement.current());
    instance.addCommand(monaco.KeyMod.CtrlCmd | monaco.KeyMod.Shift | monaco.KeyCode.Enter, () => runAll.current());
  };

  const snapshot = schema?.status === "ready" ? schema.snapshot : null;
  const step = current(steps);
  const answer = result?.answer ?? null;

  /** A key followed from the result, or a step of the table it led to: a new step. */
  const go = async (view: TableView) => {
    if (step.kind === "result" && !(await keepsEdits())) return;
    if (step.kind === "result") setPending(NO_CHANGES);
    setSteps((h) => push(h, { kind: "table", view }));
  };

  const openInNewTab = (view: TableView) => useDbBrowserStore.getState().openTable(connection.id, view.table, view);

  const notEditable = (reason: DbConsoleResult["read_only_reason"]): string | null => {
    switch (reason) {
      case "query":
        return t("dbb.console.notEditable.query");
      case "read_only":
        return t("dbb.grid.readOnly");
      case "no_key":
        return t("dbb.grid.noKey");
      case "key_missing":
        return t("dbb.console.notEditable.keyMissing");
      default:
        return null;
    }
  };

  /** Forward from the result to the table a key led to, which drops the result's edits. */
  const forwardFromResult = async () => {
    if (!canGoForward(steps) || !(await keepsEdits())) return;
    setPending(NO_CHANGES);
    setSteps(forward);
  };

  /** ⌘] on the result walks forward, as in a table tab; there is nothing before the result. */
  const onResultKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const chord = eventToChord(e.nativeEvent);
    if (chord !== "Mod+[" && chord !== "Mod+]") return;
    e.preventDefault();
    e.stopPropagation();
    if (chord === "Mod+]") void forwardFromResult();
  };

  // The result as a page of rows: all of it, read once, with no page after it.
  const resultPage: DbPage | null = answer
    ? { columns: answer.columns, rows: answer.rows, has_more: false, key_columns: answer.key_columns, read_only: false }
    : null;

  const schemaStatus =
    schema === undefined || schema.status === "loading"
      ? t("dbb.console.schemaReading")
      : schema.status === "error"
        ? t("dbb.console.schemaFailed")
        : t("dbb.console.schemaReady", { count: schema.snapshot.tables.length });
  const failures = log.filter((entry) => !entry.ok).length;

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex items-center gap-1.5 border-b border-[var(--cf-border)] px-2 py-1">
        <Button size="sm" variant="primary" icon={Play} pending={running} onClick={() => runStatement.current()}>
          {t("dbb.console.run")} <span className="opacity-70">{chordLabel(RUN)}</span>
        </Button>
        <Button size="sm" variant="secondary" icon={FastForward} disabled={running} onClick={() => runAll.current()}>
          {t("dbb.console.runAll")} <span className="opacity-70">{chordLabel(RUN_ALL)}</span>
        </Button>
        <span className="ml-2 text-badge text-[var(--cf-text-muted)]" aria-live="polite">
          {schemaStatus}
        </span>
        <span className="ml-auto flex min-w-0 items-center gap-1.5 text-badge text-[var(--cf-text-muted)]">
          {connection.read_only && (
            <span className="flex items-center gap-1">
              <Lock size={12} aria-hidden />
              {t("dbb.console.readOnlyHint")}
              <span aria-hidden>·</span>
            </span>
          )}
          <Database size={12} className="shrink-0 text-[var(--cf-accent)]" aria-hidden />
          <span className="truncate">
            {connection.name} · {t(DRIVERS[connection.driver].label)} · {whereOf(connection)}
          </span>
        </span>
      </div>

      <div className="min-h-[80px] flex-1">
        <Editor
          height="100%"
          language="sql"
          value={tab.sql}
          theme={monacoTheme}
          onChange={(next) => setSql(tab.id, next ?? "")}
          onMount={onMount}
          options={{
            ...OVERFLOW_SAFE_OPTIONS,
            minimap: { enabled: false },
            fontSize: 13,
            lineNumbers: "on",
            renderLineHighlight: "line",
            scrollBeyondLastLine: false,
            automaticLayout: true,
            wordWrap: "off",
            padding: { top: 8 },
            quickSuggestions: { other: true, comments: false, strings: false },
            suggestOnTriggerCharacters: true,
            wordBasedSuggestions: "off",
            tabSize: 2,
            scrollbar: { verticalScrollbarSize: 8, horizontalScrollbarSize: 8 },
          }}
        />
      </div>

      <ResizeHandle
        axis="y"
        value={resultsHeight}
        min={80}
        max={Math.max(160, Math.round(window.innerHeight * 0.75))}
        invert
        onChange={setResultsHeight}
        onCommit={setResultsHeight}
      />

      <section aria-label={t("dbb.console.results")} style={{ height: resultsHeight }} className="flex shrink-0 flex-col border-t border-[var(--cf-border)]">
        <div role="tablist" aria-label={t("dbb.console.results")} className="flex items-center gap-1 border-b border-[var(--cf-border)] px-2">
          {(["result", "output"] as const).map((id) => (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={pane === id}
              onClick={() => setPane(id)}
              className={`cf-focusable -mb-px border-b-2 px-2 py-1 text-ui ${
                pane === id ? "border-[var(--cf-accent)] text-[var(--cf-text)]" : "border-transparent text-[var(--cf-text-muted)] hover:text-[var(--cf-text)]"
              }`}
            >
              {id === "result" ? t("dbb.console.resultTab") : t("dbb.console.output")}
              {id === "output" && failures > 0 && <span className="ml-1 text-[var(--cf-danger)]">({failures})</span>}
            </button>
          ))}
          {answer && pane === "result" && step.kind === "result" && (
            <span className="ml-auto flex items-center gap-3 text-badge text-[var(--cf-text-muted)]">
              {answer.columns.length > 0 && <span className="tabular-nums">{t("dbb.console.rows", { count: answer.rows.length })}</span>}
              {answer.truncated && <span className="text-[var(--cf-warning)]">{t("dbb.console.truncated", { count: answer.rows.length })}</span>}
              <span className="tabular-nums">{answer.elapsed_ms} ms</span>
            </span>
          )}
        </div>

        {pane === "output" ? (
          <ol aria-label={t("dbb.console.output")} className="min-h-0 flex-1 overflow-y-auto px-2 py-1 font-mono text-badge">
            {log.length === 0 ? (
              <li className="text-[var(--cf-text-muted)]">{t("dbb.console.empty", { run: chordLabel(RUN), all: chordLabel(RUN_ALL) })}</li>
            ) : (
              log.map((entry) => (
                <li key={entry.id} className="flex gap-2 py-0.5">
                  <span className="shrink-0 tabular-nums text-[var(--cf-text-muted)]">[{entry.at}]</span>
                  <span className="min-w-0">
                    <span className="text-[var(--cf-text)]">{entry.sql}</span>
                    <span className={`block whitespace-pre-wrap ${entry.ok ? "text-[var(--cf-text-muted)]" : "text-[var(--cf-danger)]"}`}>
                      {entry.message}
                    </span>
                  </span>
                </li>
              ))
            )}
          </ol>
        ) : step.kind === "table" ? (
          <TableBrowser
            connection={connection}
            schema={snapshot}
            view={step.view}
            // The first step back from a table is the query's own result.
            canGoBack={canGoBack(steps)}
            canGoForward={canGoForward(steps)}
            onNavigate={(view) => setSteps((h) => push(h, { kind: "table", view }))}
            onUpdate={(view) => setSteps((h) => replace(h, { kind: "table", view }))}
            onBack={() => setSteps(back)}
            onForward={() => setSteps(forward)}
            onOpenInNewTab={openInNewTab}
          />
        ) : answer && resultPage && answer.columns.length > 0 ? (
          <div className="flex min-h-0 flex-1 flex-col outline-none" tabIndex={-1} onKeyDown={onResultKeyDown}>
            {canGoForward(steps) && (
              <div className="flex items-center gap-1.5 border-b border-[var(--cf-border)] px-2 py-1">
                <IconButton label="dbb.grid.back" icon={ArrowLeft} shortcutLabel={chordLabel("Mod+[")} disabled onClick={() => undefined} />
                <IconButton
                  label="dbb.grid.forward"
                  icon={ArrowRight}
                  shortcutLabel={chordLabel("Mod+]")}
                  onClick={() => void forwardFromResult()}
                />
                <span className="text-ui font-medium text-[var(--cf-text)]">{t("dbb.console.queryStep")}</span>
              </div>
            )}
            <EditableRows
              connection={connection}
              schema={snapshot}
              table={answer.source}
              label={t("dbb.console.result")}
              shown={resultPage}
              drawn={resultPage}
              dimmed={running}
              pageKey={`result-${result?.run ?? 0}`}
              pending={pending}
              onPendingChange={setPending}
              rowNumber={(row) => String(row + 1)}
              readOnlyNote={notEditable(answer.read_only_reason)}
              sort={null}
              onGo={(view) => void go(view)}
              onOpenInNewTab={openInNewTab}
              // The save already dropped the edits: read the same query again, without asking.
              onSaved={() => result && void execute(result.sql, false)}
            />
          </div>
        ) : (
          <p className="p-3 text-body text-[var(--cf-text-muted)]">
            {result ? t("dbb.console.noRows") : t("dbb.console.empty", { run: chordLabel(RUN), all: chordLabel(RUN_ALL) })}
          </p>
        )}
      </section>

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
