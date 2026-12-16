import { useState } from "react";
import { Cable, Plug, Trash2 } from "lucide-react";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { Modal } from "../common/Modal";
import { Select } from "../common/Select";
import { TextField } from "../common/TextField";
import { dbmlDeleteConnection, dbmlSaveConnection, dbmlTestConnection } from "../../lib/ipc/commands";
import { apiPickFile } from "../../lib/ipc/apiCommands";
import { connectionRefusal } from "../../lib/dbml/connectionError";
import { DRIVERS } from "../../lib/dbml/drivers";
import { confirmAction } from "../../state/confirmStore";
import { useDbBrowserStore } from "../../state/dbBrowserStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import { DBML_DRIVERS, type DbmlConnection, type DbmlDriver, type Workspace } from "../../types/domain";
import { draftOf, type Draft } from "./connectionDraft";

/**
 * Creating or editing one connection, as a dialog over the browser (DBML-023): DataGrip's "Data
 * Sources" window rather than a form that takes the browser's place, so opening a console or a
 * table is never hidden behind it.
 *
 * Save stores it and closes. Test saves first — the backend reads the password out of the credential
 * store by connection id, so there is nothing to test until the connection exists — and stays open
 * on what was saved, now with an id, so the next save edits it rather than adding a twin.
 *
 * The password field is write-only in both directions: never populated, and sent blank means "leave
 * what is stored", so editing a port does not require retyping the secret.
 */
export function ConnectionModal({
  initial,
  workspaces,
  onSaved,
  onDeleted,
  onClose,
}: {
  initial: Draft;
  workspaces: Workspace[];
  /** After every save, the test's included: the list behind the dialog is read again. */
  onSaved: (connection: DbmlConnection) => void;
  onDeleted: (connectionId: string) => void;
  onClose: () => void;
}) {
  const t = useT();
  const pushToast = useToastStore((s) => s.pushToast);
  const [draft, setDraft] = useState(initial);
  const [busy, setBusy] = useState(false);

  const save = async (): Promise<DbmlConnection | null> => {
    setBusy(true);
    try {
      const port = draft.port.trim().length > 0 ? Number(draft.port) : null;
      const saved = await dbmlSaveConnection({
        id: draft.id,
        workspace_id: draft.workspaceId,
        name: draft.name.trim().length > 0 ? draft.name.trim() : t("dbml.db.untitled"),
        driver: draft.driver,
        host: draft.host.trim() || null,
        port: port !== null && Number.isFinite(port) ? port : null,
        database: draft.database.trim() || null,
        username: draft.username.trim() || null,
        file_path: draft.filePath.trim() || null,
        use_tls: draft.useTls,
        read_only: draft.readOnly,
        password: draft.password.length > 0 ? draft.password : null,
      });
      onSaved(saved);
      return saved;
    } catch (e) {
      pushErrorToast(String(e));
      return null;
    } finally {
      setBusy(false);
    }
  };

  const saveAndClose = async () => {
    if ((await save()) !== null) onClose();
  };

  const test = async () => {
    const saved = await save();
    if (saved === null) return;
    setDraft(draftOf(saved));

    setBusy(true);
    try {
      await dbmlTestConnection(saved.id);
      pushToast(t("dbml.db.testOk"), "success");
    } catch (e) {
      const refusal = connectionRefusal(e);
      pushErrorToast(refusal === null ? String(e) : t("dbml.db.testFailed", { error: refusal }));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    const id = draft.id;
    if (id === null) return;
    if (!(await confirmAction(t("dbml.db.deleteConfirm", { name: initial.name }), true, t("dbml.db.delete")))) return;

    setBusy(true);
    try {
      await dbmlDeleteConnection(id);
      useDbBrowserStore.getState().forgetConnection(id);
      onDeleted(id);
      onClose();
    } catch (e) {
      pushErrorToast(String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      title={draft.id === null ? "dbconn.newTitle" : "dbconn.editTitle"}
      titleParams={{ name: initial.name }}
      icon={Cable}
      size="lg"
      scroll
      dismissible={!busy}
      onClose={onClose}
      footer={
        <div className="flex w-full items-center gap-2">
          {draft.id !== null && (
            <Button variant="secondary" icon={Trash2} disabled={busy} onClick={() => void remove()}>
              {t("dbml.db.delete")}
            </Button>
          )}
          <span className="ml-auto" />
          <Button variant="secondary" disabled={busy} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button variant="secondary" icon={Plug} pending={busy} disabled={busy} onClick={() => void test()}>
            {t("dbml.db.test")}
          </Button>
          <Button variant="primary" disabled={busy} onClick={() => void saveAndClose()}>
            {t("dbml.db.save")}
          </Button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <DraftForm draft={draft} workspaces={workspaces} onChange={setDraft} disabled={busy} />
        <p className="text-badge text-[var(--cf-text-muted)]">{t("dbml.db.passwordHint")}</p>
      </div>
    </Modal>
  );
}

/** The fields, which differ for the one engine that is a file rather than a server. */
function DraftForm({
  draft,
  workspaces,
  onChange,
  disabled,
}: {
  draft: Draft;
  workspaces: Workspace[];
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
    <div className="flex flex-col gap-3">
      <div className="flex gap-2">
        <label className="flex min-w-0 flex-1 flex-col gap-1.5">
          <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.name")}</span>
          <TextField
            look="card"
            value={draft.name}
            onChange={(e) => set({ name: e.target.value })}
            disabled={disabled}
            placeholder={t("dbml.db.namePlaceholder")}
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
              // IRIS has no TLS yet (DBML-030): switching to it clears a mark it would refuse.
              set({ driver, port: port === null ? "" : String(port), ...(driver === "iris" ? { useTls: false } : {}) });
            }}
            ariaLabel={t("dbml.db.engine")}
            options={DBML_DRIVERS.map((driver) => ({ value: driver, label: t(DRIVERS[driver].label) }))}
          />
        </label>
      </div>
      {draft.driver === "iris" && (
        <p className="text-badge text-[var(--cf-text-muted)]">{t("dbml.db.irisKitHint")}</p>
      )}

      {draft.driver === "sqlite" ? (
        <div className="flex items-end gap-2">
          <label className="flex min-w-0 flex-1 flex-col gap-1.5">
            <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.file")}</span>
            <TextField
              look="card"
              value={draft.filePath}
              onChange={(e) => set({ filePath: e.target.value })}
              disabled={disabled}
              placeholder="/ruta/a/base.db"
              className="font-mono"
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
              <TextField
                look="card"
                value={draft.host}
                onChange={(e) => set({ host: e.target.value })}
                disabled={disabled}
              />
            </label>
            <label className="flex w-28 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.port")}</span>
              <TextField
                look="card"
                value={draft.port}
                onChange={(e) => set({ port: e.target.value.replace(/\D/g, "") })}
                disabled={disabled}
                inputMode="numeric"
              />
            </label>
          </div>

          <div className="flex gap-2">
            <label className="flex min-w-0 flex-1 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">
                {t(draft.driver === "iris" ? "dbml.db.namespace" : "dbml.db.database")}
              </span>
              <TextField
                look="card"
                value={draft.database}
                onChange={(e) => set({ database: e.target.value })}
                disabled={disabled}
                placeholder={draft.driver === "iris" ? "USER" : undefined}
              />
            </label>
            <label className="flex min-w-0 flex-1 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.username")}</span>
              <TextField
                look="card"
                value={draft.username}
                onChange={(e) => set({ username: e.target.value })}
                disabled={disabled}
                autoComplete="off"
              />
            </label>
          </div>

          <div className="flex items-end gap-2">
            <label className="flex min-w-0 flex-1 flex-col gap-1.5">
              <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.password")}</span>
              <TextField
                look="card"
                type="password"
                value={draft.password}
                onChange={(e) => set({ password: e.target.value })}
                disabled={disabled}
                autoComplete="new-password"
                placeholder={draft.id === null ? "" : t("dbml.db.passwordKept")}
              />
            </label>
            {/* The checkbox carries no label of its own; wrapping it is what associates the two. */}
            <label className="flex shrink-0 cursor-pointer items-center gap-2 pb-2">
              <Checkbox
                checked={draft.useTls}
                onChange={(checked) => set({ useTls: checked })}
                disabled={disabled || draft.driver === "iris"}
              />
              <span className="text-body text-[var(--cf-text)]">{t("dbml.db.tls")}</span>
            </label>
          </div>
          {draft.driver === "iris" && (
            <p className="text-badge text-[var(--cf-text-muted)]">{t("dbml.db.tlsIrisUnsupported")}</p>
          )}
        </>
      )}

      {/* Moving is for a saved connection: a new one is created in the workspace it is made from. */}
      {draft.id !== null && workspaces.length > 1 && (
        <label className="flex flex-col gap-1.5">
          <span className="text-relaxed text-[var(--cf-text)]">{t("dbconn.workspace")}</span>
          <Select
            value={draft.workspaceId}
            onChange={(workspaceId) => set({ workspaceId })}
            ariaLabel={t("dbconn.workspace")}
            options={workspaces.map((w) => ({ value: w.id, label: w.name }))}
          />
          <span className="text-badge text-[var(--cf-text-muted)]">{t("dbconn.workspaceHint")}</span>
        </label>
      )}

      <label className="flex cursor-pointer items-start gap-2">
        <Checkbox checked={draft.readOnly} onChange={(checked) => set({ readOnly: checked })} disabled={disabled} />
        <span className="flex flex-col">
          <span className="text-body text-[var(--cf-text)]">{t("dbb.readOnly")}</span>
          <span className="text-badge text-[var(--cf-text-muted)]">{t("dbb.readOnlyHint")}</span>
        </span>
      </label>
    </div>
  );
}
