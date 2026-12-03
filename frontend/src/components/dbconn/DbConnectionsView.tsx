import { useEffect, useState } from "react";
import { Cable, Plug, Plus, Trash2 } from "lucide-react";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { PanelHeader } from "../common/PanelHeader";
import { Select } from "../common/Select";
import { SkeletonRows } from "../common/Skeleton";
import { EmptyState } from "../common/EmptyState";
import { CARD } from "../common/panelChrome";
import {
  dbmlDeleteConnection,
  dbmlListConnections,
  dbmlSaveConnection,
  dbmlTestConnection,
} from "../../lib/ipc/commands";
import { apiPickFile } from "../../lib/ipc/apiCommands";
import { connectionRefusal } from "../../lib/dbml/connectionError";
import { DRIVERS, whereOf } from "../../lib/dbml/drivers";
import { confirmAction } from "../../state/confirmStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import { useT } from "../../state/languageStore";
import { DBML_DRIVERS, type DbmlConnection, type DbmlDriver } from "../../types/domain";

/** A connection being edited. Distinct from the saved shape by carrying a password. */
interface Draft {
  id: string | null;
  name: string;
  driver: DbmlDriver;
  host: string;
  port: string;
  database: string;
  username: string;
  filePath: string;
  useTls: boolean;
  password: string;
}

const EMPTY: Draft = {
  id: null,
  name: "",
  driver: "postgres",
  host: "localhost",
  port: "5432",
  database: "",
  username: "",
  filePath: "",
  useTls: false,
  password: "",
};

function draftOf(connection: DbmlConnection): Draft {
  return {
    id: connection.id,
    name: connection.name,
    driver: connection.driver,
    host: connection.host ?? "",
    port: connection.port === null ? "" : String(connection.port),
    database: connection.database ?? "",
    username: connection.username ?? "",
    filePath: connection.file_path ?? "",
    useTls: connection.use_tls,
    // Always blank: the backend cannot return it, and a placeholder that looks like a password
    // would invite somebody to "clear" it (DBML-024).
    password: "",
  };
}

const FIELD =
  "cf-focusable w-full rounded-control border border-[var(--cf-border)] bg-[var(--cf-bg)] px-2 py-1.5 text-body text-[var(--cf-text)] outline-none disabled:opacity-60";

/**
 * Tools → DB connections: defining, testing and deleting the databases the schema designer can read
 * a schema out of (DBML-023).
 *
 * It used to be a panel inside the schema importer, which put a machine-wide list — a connection is
 * scoped to neither a project nor a workspace (03-storage.md) — inside a dialog of one repository's
 * schema module. Here it sits under Tools, beside the API client, with the other things that do not
 * change when the selected repository does; the importer keeps only a picker that links back here.
 *
 * The password field is write-only in both directions: never populated, and sent blank means "leave
 * what is stored", so editing a port does not require retyping the secret.
 */
export function DbConnectionsView() {
  const t = useT();
  const pushToast = useToastStore((s) => s.pushToast);

  /** Null until the first list arrives — "loading" and "there are none" are different screens. */
  const [connections, setConnections] = useState<DbmlConnection[] | null>(null);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    void (async () => {
      try {
        const saved = await dbmlListConnections();
        setConnections(saved);
        // Opening straight into the form when there is nothing saved saves a click that has only
        // one possible outcome.
        if (saved.length === 0) setDraft(EMPTY);
      } catch (e) {
        setConnections([]);
        pushErrorToast(String(e));
      }
    })();
  }, []);

  const save = async (): Promise<string | null> => {
    if (draft === null) return null;
    setBusy(true);
    try {
      const port = draft.port.trim().length > 0 ? Number(draft.port) : null;
      const saved = await dbmlSaveConnection({
        id: draft.id,
        name: draft.name.trim().length > 0 ? draft.name.trim() : t("dbml.db.untitled"),
        driver: draft.driver,
        host: draft.host.trim() || null,
        port: port !== null && Number.isFinite(port) ? port : null,
        database: draft.database.trim() || null,
        username: draft.username.trim() || null,
        file_path: draft.filePath.trim() || null,
        use_tls: draft.useTls,
        password: draft.password.length > 0 ? draft.password : null,
      });
      setConnections(await dbmlListConnections());
      // Stays open on what was saved, now with an id: the next save edits it rather than adding a twin.
      setDraft(draftOf(saved));
      return saved.id;
    } catch (e) {
      pushErrorToast(String(e));
      return null;
    } finally {
      setBusy(false);
    }
  };

  const test = async () => {
    // Saved first: the backend reads the password out of the credential store by connection id, so
    // there is nothing to test until the connection exists.
    const id = await save();
    if (id === null) return;

    setBusy(true);
    try {
      await dbmlTestConnection(id);
      pushToast(t("dbml.db.testOk"), "success");
    } catch (e) {
      const refusal = connectionRefusal(e);
      pushErrorToast(refusal === null ? String(e) : t("dbml.db.testFailed", { error: refusal }));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    const found = connections?.find((c) => c.id === draft?.id);
    if (!found) return;
    if (!(await confirmAction(t("dbml.db.deleteConfirm", { name: found.name }), true, t("dbml.db.delete")))) return;

    setBusy(true);
    try {
      await dbmlDeleteConnection(found.id);
      const left = await dbmlListConnections();
      setConnections(left);
      setDraft(left.length === 0 ? EMPTY : null);
    } catch (e) {
      pushErrorToast(String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className={`flex h-full flex-col overflow-hidden ${CARD}`}>
      <PanelHeader
        title="nav.module.dbconnections"
        icon={Cable}
        actions={
          <Button variant="secondary" icon={Plus} disabled={busy} onClick={() => setDraft(EMPTY)}>
            {t("dbml.db.add")}
          </Button>
        }
      />

      {connections === null ? (
        <SkeletonRows count={6} />
      ) : (
        <div className="flex min-h-0 flex-1">
          <aside aria-label={t("dbconn.list")} className="flex w-64 shrink-0 flex-col border-r border-[var(--cf-border)]">
            <p className="px-3 pb-2 pt-3 text-badge text-[var(--cf-text-muted)]">{t("dbconn.scopeHint")}</p>
            {connections.length === 0 ? (
              <EmptyState icon={Cable} title={t("dbconn.empty")} subtitle={t("dbconn.emptyHint")} />
            ) : (
              <ul className="min-h-0 flex-1 space-y-0.5 overflow-y-auto px-2 pb-2">
                {connections.map((connection) => {
                  const selected = draft?.id === connection.id;
                  return (
                    <li key={connection.id}>
                      <button
                        type="button"
                        aria-current={selected ? "true" : undefined}
                        disabled={busy}
                        onClick={() => setDraft(draftOf(connection))}
                        className={`cf-focusable flex w-full flex-col rounded-md px-2 py-1.5 text-left transition-colors disabled:opacity-60 ${
                          selected
                            ? "bg-[var(--cf-accent-soft)]"
                            : "hover:bg-overlay-hover"
                        }`}
                      >
                        <span className="truncate text-ui font-medium text-[var(--cf-text)]">{connection.name}</span>
                        <span className="truncate text-badge text-[var(--cf-text-muted)]">
                          {t(DRIVERS[connection.driver].label)} · {whereOf(connection)}
                        </span>
                      </button>
                    </li>
                  );
                })}
              </ul>
            )}
          </aside>

          <section className="min-w-0 flex-1 overflow-y-auto p-4">
            {draft === null ? (
              <p className="text-body text-[var(--cf-text-muted)]">{t("dbconn.pick")}</p>
            ) : (
              <div className="flex max-w-2xl flex-col gap-3">
                <DraftForm draft={draft} onChange={setDraft} disabled={busy} />
                <div className="flex items-center justify-between gap-2">
                  <span className="text-badge text-[var(--cf-text-muted)]">{t("dbml.db.passwordHint")}</span>
                  <div className="flex shrink-0 gap-2">
                    {draft.id !== null && (
                      <Button variant="secondary" icon={Trash2} disabled={busy} onClick={() => void remove()}>
                        {t("dbml.db.delete")}
                      </Button>
                    )}
                    {/* Discarding a new connection with nothing saved would leave an empty page with
                        nothing to pick, so the button is offered only when there is a list to go back to. */}
                    {connections.length > 0 && (
                      <Button variant="secondary" disabled={busy} onClick={() => setDraft(null)}>
                        {t("dbconn.discard")}
                      </Button>
                    )}
                    <Button variant="secondary" icon={Plug} pending={busy} disabled={busy} onClick={() => void test()}>
                      {t("dbml.db.test")}
                    </Button>
                    <Button variant="primary" disabled={busy} onClick={() => void save()}>
                      {t("dbml.db.save")}
                    </Button>
                  </div>
                </div>
              </div>
            )}
          </section>
        </div>
      )}
    </div>
  );
}

/** The fields, which differ for the one engine that is a file rather than a server. */
function DraftForm({
  draft,
  onChange,
  disabled,
}: {
  draft: Draft;
  onChange: (next: Draft) => void;
  disabled: boolean;
}) {
  const t = useT();
  const set = (patch: Partial<Draft>) => onChange({ ...draft, ...patch });

  const pick = async () => {
    const path = await apiPickFile(["db", "sqlite", "sqlite3", "db3"]);
    if (path !== null) set({ filePath: path, name: draft.name || (path.split(/[\\/]/).pop() ?? "") });
  };

  return (
    <div className="flex flex-col gap-3 rounded-md border border-[var(--cf-border)] p-3">
      <div className="flex gap-2">
        <label className="flex min-w-0 flex-1 flex-col gap-1.5">
          <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.name")}</span>
          <input
            value={draft.name}
            onChange={(e) => set({ name: e.target.value })}
            disabled={disabled}
            placeholder={t("dbml.db.namePlaceholder")}
            className={FIELD}
          />
        </label>
        <label className="flex w-48 flex-col gap-1.5">
          <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.engine")}</span>
          <Select
            value={draft.driver}
            onChange={(value) => {
              // `options` below is built from `DBML_DRIVERS`, so every value it can hand back is one.
              const driver = value as DbmlDriver;
              const port = DRIVERS[driver].defaultPort;
              set({ driver, port: port === null ? "" : String(port) });
            }}
            ariaLabel={t("dbml.db.engine")}
            options={DBML_DRIVERS.map((driver) => ({ value: driver, label: t(DRIVERS[driver].label) }))}
          />
        </label>
      </div>

      {draft.driver === "sqlite" ? (
        <div className="flex items-end gap-2">
          <label className="flex min-w-0 flex-1 flex-col gap-1.5">
            <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.file")}</span>
            <input
              value={draft.filePath}
              onChange={(e) => set({ filePath: e.target.value })}
              disabled={disabled}
              placeholder="/ruta/a/base.db"
              className={`${FIELD} font-mono`}
            />
          </label>
          <Button variant="secondary" disabled={disabled} onClick={() => void pick()}>
            {t("dbml.import.pickFile")}
          </Button>
        </div>
      ) : (
        <>
          <div className="flex gap-2">
            <label className="flex min-w-0 flex-1 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.host")}</span>
              <input
                value={draft.host}
                onChange={(e) => set({ host: e.target.value })}
                disabled={disabled}
                className={FIELD}
              />
            </label>
            <label className="flex w-28 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.port")}</span>
              <input
                value={draft.port}
                onChange={(e) => set({ port: e.target.value.replace(/\D/g, "") })}
                disabled={disabled}
                inputMode="numeric"
                className={FIELD}
              />
            </label>
          </div>

          <div className="flex gap-2">
            <label className="flex min-w-0 flex-1 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.database")}</span>
              <input
                value={draft.database}
                onChange={(e) => set({ database: e.target.value })}
                disabled={disabled}
                className={FIELD}
              />
            </label>
            <label className="flex min-w-0 flex-1 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.username")}</span>
              <input
                value={draft.username}
                onChange={(e) => set({ username: e.target.value })}
                disabled={disabled}
                autoComplete="off"
                className={FIELD}
              />
            </label>
          </div>

          <div className="flex items-end gap-2">
            <label className="flex min-w-0 flex-1 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.password")}</span>
              <input
                type="password"
                value={draft.password}
                onChange={(e) => set({ password: e.target.value })}
                disabled={disabled}
                autoComplete="new-password"
                placeholder={draft.id === null ? "" : t("dbml.db.passwordKept")}
                className={FIELD}
              />
            </label>
            {/* The checkbox carries no label of its own; wrapping it is what associates the two. */}
            <label className="flex shrink-0 cursor-pointer items-center gap-2 pb-2">
              <Checkbox
                checked={draft.useTls}
                onChange={(checked) => set({ useTls: checked })}
                disabled={disabled}
              />
              <span className="text-body text-[var(--cf-text)]">{t("dbml.db.tls")}</span>
            </label>
          </div>
        </>
      )}
    </div>
  );
}
