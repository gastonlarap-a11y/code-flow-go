import { useEffect, useState } from "react";
import { Cable } from "lucide-react";
import { Button } from "../common/Button";
import { Select } from "../common/Select";
import { dbmlListConnections } from "../../lib/ipc/commands";
import { DRIVERS } from "../../lib/dbml/drivers";
import { pushErrorToast } from "../../state/toastStore";
import { useT } from "../../state/languageStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import type { DbmlConnection } from "../../types/domain";

/**
 * Which saved database the schema importer reads from (DBML-023).
 *
 * Only *chooses*, among the connections of the workspace the repository is in. Defining, testing and
 * deleting them is Tools → DB connections (`DbConnectionsView`), because a connection belongs to the
 * workspace rather than to the repository this importer writes into. `onManage` is the way there —
 * the importer closes itself and opens it.
 */
export function DbConnectionPicker({
  onReady,
  onManage,
  disabled,
}: {
  /** The connection to read from, or null while none is chosen or none exists. */
  onReady: (connectionId: string | null) => void;
  onManage: () => void;
  disabled: boolean;
}) {
  const t = useT();
  /** Null until the list arrives, so "loading" does not flash the "there are none" message. */
  const [connections, setConnections] = useState<DbmlConnection[] | null>(null);
  const [selected, setSelected] = useState<string | null>(null);

  useEffect(() => {
    void (async () => {
      try {
        // The repository open is one of the active workspace's, so its connections are those.
        const workspaceId = useWorkspaceStore.getState().activeWorkspaceId;
        const saved = workspaceId === null ? [] : await dbmlListConnections(workspaceId);
        setConnections(saved);
        const first = saved[0]?.id ?? null;
        setSelected(first);
        onReady(first);
      } catch (e) {
        setConnections([]);
        pushErrorToast(String(e));
      }
    })();
    // Once, on mount: `onReady` is a fresh closure on every render of the parent.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const choose = (id: string) => {
    setSelected(id);
    onReady(id);
  };

  if (connections === null) return null;

  const manage = (
    <Button variant="secondary" icon={Cable} disabled={disabled} onClick={onManage}>
      {t("dbml.db.manage")}
    </Button>
  );

  if (connections.length === 0) {
    return (
      <div className="flex items-center justify-between gap-3 rounded-md border border-[var(--cf-border)] p-3">
        <p className="text-body text-[var(--cf-text-muted)]">{t("dbml.db.none")}</p>
        {manage}
      </div>
    );
  }

  return (
    <div className="flex items-end gap-2">
      <label className="flex min-w-0 flex-1 flex-col gap-1.5">
        <span className="text-relaxed text-[var(--cf-text)]">{t("dbml.db.connection")}</span>
        <Select
          value={selected ?? ""}
          onChange={choose}
          ariaLabel={t("dbml.db.connection")}
          options={connections.map((c) => ({ value: c.id, label: `${c.name} · ${t(DRIVERS[c.driver].label)}` }))}
        />
      </label>
      {manage}
    </div>
  );
}
