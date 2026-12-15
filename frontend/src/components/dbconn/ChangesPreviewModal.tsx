import { Save } from "lucide-react";
import { Button } from "../common/Button";
import { Modal } from "../common/Modal";
import { useT } from "../../state/languageStore";

/**
 * What a save or a script is about to run, shown before it runs (26-db-browser.md DBB-006, DBB-008).
 *
 * The statements are for reading: a grid save sends its values as parameters, and these are the same
 * statements with the values written in.
 */
export function ChangesPreviewModal({
  statements,
  pending,
  title = "dbb.preview.title",
  confirmLabel = "dbb.preview.run",
  onCancel,
  onConfirm,
}: {
  statements: string[];
  pending: boolean;
  title?: "dbb.preview.title" | "dbb.console.confirmTitle";
  confirmLabel?: "dbb.preview.run" | "dbb.console.run";
  onCancel: () => void;
  onConfirm: () => void;
}) {
  const t = useT();
  return (
    <Modal
      title={title}
      subtitle={t("dbb.preview.subtitle", { count: statements.length })}
      icon={Save}
      size="xl"
      scroll
      onClose={onCancel}
      footer={
        <>
          <Button variant="secondary" disabled={pending} onClick={onCancel}>
            {t("dbb.preview.cancel")}
          </Button>
          <Button variant="primary" pending={pending} onClick={onConfirm}>
            {t(confirmLabel)}
          </Button>
        </>
      }
    >
      <ol className="flex flex-col gap-1.5">
        {statements.map((statement, i) => (
          <li
            key={i}
            className="whitespace-pre-wrap break-all rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 font-mono text-ui text-[var(--cf-text)]"
          >
            {statement}
          </li>
        ))}
      </ol>
    </Modal>
  );
}
