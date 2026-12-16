import { useState } from "react";
import { Layers } from "lucide-react";
import { Button } from "../common/Button";
import { Modal } from "../common/Modal";
import { useT } from "../../state/languageStore";
import type { DbmlConnection } from "../../types/domain";
import { pickSchemas } from "./connectionActions";
import { SchemaPicker } from "./SchemaPicker";
import { pickOf, wireOf, type SchemaPick } from "./schemaPick";

/**
 * Choosing, from the tree, which schemas a connection reads (26-db-browser.md DBB-015). Saving
 * stores the pick and reads the schema again with it.
 */
export function SchemaPickerModal({
  connection,
  onSaved,
  onClose,
}: {
  connection: DbmlConnection;
  /** After the save: the list of connections behind it is read again. */
  onSaved: () => void;
  onClose: () => void;
}) {
  const t = useT();
  const [pick, setPick] = useState<SchemaPick>(pickOf(connection.schemas));
  const [busy, setBusy] = useState(false);
  const wire = wireOf(pick);

  const save = async () => {
    if (wire === null) return;
    setBusy(true);
    const saved = await pickSchemas(connection, wire);
    setBusy(false);
    if (saved === null) return;
    onSaved();
    onClose();
  };

  return (
    <Modal
      title="dbb.schemas.title"
      subtitle={connection.name}
      icon={Layers}
      size="md"
      scroll
      dismissible={!busy}
      onClose={onClose}
      footer={
        <div className="flex w-full items-center gap-2">
          {wire === null && <span className="text-badge text-[var(--cf-text-muted)]">{t("dbb.schemas.pickOne")}</span>}
          <span className="ml-auto" />
          <Button variant="secondary" disabled={busy} onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button variant="primary" pending={busy} disabled={busy || wire === null} onClick={() => void save()}>
            {t("dbml.db.save")}
          </Button>
        </div>
      }
    >
      <SchemaPicker connectionId={connection.id} pick={pick} onChange={setPick} disabled={busy} />
    </Modal>
  );
}
