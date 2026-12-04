import { useEffect, useState } from "react";
import { Check, KeyRound, Pencil, Trash2 } from "lucide-react";
import { Button } from "../common/Button";
import { Field } from "./Field";
import { FIELD_INPUT } from "./fieldStyles";
import { deleteAdoPat } from "../../lib/ipc/commands";
import {
  addAdoConnection,
  adoEditProblem,
  editAdoConnection,
  loadAdoConnections,
  normalizeAdoOrg,
  saveAdoConnections,
} from "../../lib/adoConnections";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import { useT } from "../../state/languageStore";
import type { AdoConnection } from "../../types/domain";

const PROBLEM_KEY = { emptyOrg: "settings.adoEmptyOrg", duplicateOrg: "settings.adoDuplicateOrg" } as const;

/**
 * One saved connection, editable in place. The token field starts empty and stays a password
 * field: the saved token is never read back (SEC-006), so an empty field means "keep it".
 */
function ConnectionEditor({
  connection,
  connections,
  onSaved,
  onCancel,
}: {
  connection: AdoConnection;
  connections: AdoConnection[];
  onSaved: (next: AdoConnection[], org: string) => void;
  onCancel: () => void;
}) {
  const t = useT();
  const [org, setOrg] = useState(connection.org);
  const [pat, setPat] = useState("");
  const [saving, setSaving] = useState(false);
  const cleanOrg = normalizeAdoOrg(org);
  const problem = adoEditProblem(connections, connection.org, cleanOrg);
  const unchanged = cleanOrg === connection.org && !pat.trim();

  const save = async () => {
    if (problem || unchanged) return;
    setSaving(true);
    try {
      const next = await editAdoConnection(connections, { from: connection.org, to: cleanOrg, pat });
      onSaved(next, cleanOrg);
    } catch (e) {
      pushErrorToast(t("toast.adoSaveFailed", { error: String(e) }));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-2 rounded-lg border border-[var(--cf-accent)] p-3">
      <Field label={t("settings.organization")}>
        {(field) => (
          <input {...field} autoFocus value={org} onChange={(e) => setOrg(e.target.value)} className={FIELD_INPUT} />
        )}
      </Field>
      {problem && (
        <p role="alert" className="text-ui text-[var(--cf-danger)]">
          {t(PROBLEM_KEY[problem])}
        </p>
      )}
      <Field label={t("settings.personalAccessToken")}>
        {(field) => (
          <input
            {...field}
            type="password"
            autoComplete="off"
            value={pat}
            placeholder={t("settings.keepTokenPlaceholder")}
            onChange={(e) => setPat(e.target.value)}
            className={FIELD_INPUT}
          />
        )}
      </Field>
      <div className="flex justify-end gap-2 pt-1">
        <Button variant="ghost" size="sm" disabled={saving} onClick={onCancel}>
          {t("common.cancel")}
        </Button>
        <Button variant="primary" size="sm" pending={saving} disabled={!!problem || unchanged} onClick={save}>
          {t("common.save")}
        </Button>
      </div>
    </div>
  );
}

export function AzureDevOpsSettings() {
  const t = useT();
  const [connections, setConnections] = useState<AdoConnection[]>([]);
  const [org, setOrg] = useState("");
  const [pat, setPat] = useState("");
  const [saving, setSaving] = useState(false);
  const [loaded, setLoaded] = useState(false);
  const [editing, setEditing] = useState<string | null>(null);

  useEffect(() => {
    void (async () => {
      setConnections(await loadAdoConnections());
      setLoaded(true);
    })();
  }, []);

  const handleSave = async () => {
    const cleanOrg = normalizeAdoOrg(org);
    if (!cleanOrg || !pat.trim()) return;
    setSaving(true);
    try {
      setConnections(await addAdoConnection(connections, cleanOrg, pat.trim()));
      setOrg("");
      setPat("");
      useToastStore.getState().pushToast(t("toast.adoConnected", { org: cleanOrg }), "success");
    } catch (e) {
      pushErrorToast(t("toast.adoSaveFailed", { error: String(e) }));
    } finally {
      setSaving(false);
    }
  };

  const handleRemove = async (removeOrg: string) => {
    try {
      await deleteAdoPat(removeOrg);
      const next = connections.filter((c) => c.org !== removeOrg);
      await saveAdoConnections(next);
      setConnections(next);
      useToastStore.getState().pushToast(t("toast.adoRemoved"), "info");
    } catch (e) {
      pushErrorToast(t("toast.adoRemoveFailed", { error: String(e) }));
    }
  };

  if (!loaded) return null;

  return (
    <section>
      {/* No heading of its own: the integrations row above already names the provider, and printing
          "Azure DevOps" twice, one line apart, reads as a rendering bug. The hint stays — it is the
          part that says what connecting actually does and where the token goes. */}
      <p className="mb-3 text-relaxed text-[var(--cf-text-muted)]">{t("settings.azureHint")}</p>

      {connections.length > 0 && (
        <div className="mb-3 space-y-2">
          {connections.map((conn) =>
            editing === conn.org ? (
              <ConnectionEditor
                key={conn.org}
                connection={conn}
                connections={connections}
                onCancel={() => setEditing(null)}
                onSaved={(next, savedOrg) => {
                  setConnections(next);
                  setEditing(null);
                  useToastStore.getState().pushToast(t("toast.adoUpdated", { org: savedOrg }), "success");
                }}
              />
            ) : (
              <div key={conn.org} className="flex items-center gap-3 rounded-lg border border-[var(--cf-border)] p-3">
                <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-md bg-[var(--cf-accent-soft)] text-[var(--cf-accent)]">
                  <KeyRound size={15} />
                </span>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-body font-medium">{conn.org}</p>
                  <p className="font-mono text-ui tracking-widest text-[var(--cf-text-muted)]">••••••••••••</p>
                </div>
                <span className="flex shrink-0 items-center gap-1 rounded-full bg-[color-mix(in_oklab,var(--cf-success)_16%,transparent)] px-2 py-0.5 text-badge font-medium text-[var(--cf-success)]">
                  <Check size={11} /> {t("settings.connected")}
                </span>
                <Button size="sm" icon={Pencil} className="shrink-0" onClick={() => setEditing(conn.org)}>
                  {t("settings.editConnection")}
                </Button>
                {/* Disconnecting the account is this card's destructive action, so it carries its
                    name in text rather than in a tooltip (§II.6 row 6). */}
                <Button
                  variant="danger"
                  size="sm"
                  icon={Trash2}
                  className="shrink-0"
                  onClick={() => handleRemove(conn.org)}
                >
                  {t("settings.remove")}
                </Button>
              </div>
            ),
          )}
        </div>
      )}

      <div className="space-y-2">
        <Field label={t("settings.organization")}>
          {(field) => (
            <input {...field} value={org} onChange={(e) => setOrg(e.target.value)} className={FIELD_INPUT} />
          )}
        </Field>
        <Field label={t("settings.personalAccessToken")}>
          {(field) => (
            <input
              {...field}
              type="password"
              value={pat}
              onChange={(e) => setPat(e.target.value)}
              className={FIELD_INPUT}
            />
          )}
        </Field>

        <div className="pt-1">
          <Button
            variant="primary"
            icon={KeyRound}
            pending={saving}
            disabled={!org.trim() || !pat.trim()}
            onClick={handleSave}
          >
            {saving ? t("settings.savingToken") : t("settings.saveToken")}
          </Button>
        </div>
      </div>
    </section>
  );
}
