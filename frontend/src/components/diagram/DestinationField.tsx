import { useId, useState } from "react";
import { FolderOpen } from "lucide-react";
import { Button } from "../common/Button";
import { pickFolderIn } from "../../lib/ipc/commands";
import { relativeFolder, type FolderError } from "../../lib/documentPath";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";
import type { TranslationKey } from "../../lib/i18n/translations";

/** Why the folder was refused, as the key that says so. `empty` cannot happen: empty is the root. */
const ERROR_KEYS = {
  empty: "diagram.error.empty",
  escapes: "diagram.error.escapes",
  absolute: "diagram.error.absolute",
  invalidChar: "diagram.error.invalidChar",
  unlisted: "diagram.error.unlisted",
} as const satisfies Record<FolderError, TranslationKey>;

/**
 * Where a document goes (DIAG-021): a folder of the project, typed, picked from the ones that
 * already hold documents, or chosen in the system's own dialog — which can also make a new one.
 *
 * A field rather than a tree, for the reason DIAG-018 gives: the Editor module is the tree. Empty
 * is the project's root, and a folder that does not exist yet is created with the document, so
 * nothing here has to exist before it is typed.
 */
export function DestinationField({
  rootPath,
  value,
  onChange,
  folders,
  error = null,
  disabled = false,
}: {
  rootPath: string;
  /** The folder as typed; the caller reads it through `normalizeFolder` when it is used. */
  value: string;
  onChange: (folder: string) => void;
  /** The folders offered as suggestions. */
  folders: readonly string[];
  /** Why the caller refused the folder when it tried to use it. */
  error?: FolderError | null;
  disabled?: boolean;
}) {
  const t = useT();
  const inputId = useId();
  const listId = useId();
  // A folder chosen in the dialog that is not inside the project; cleared by the next edit.
  const [outside, setOutside] = useState(false);

  const pick = async () => {
    try {
      const chosen = await pickFolderIn(rootPath);
      if (chosen === null) return;
      const folder = relativeFolder(rootPath, chosen);
      if (folder === null) {
        setOutside(true);
        return;
      }
      setOutside(false);
      onChange(folder);
    } catch (e) {
      pushErrorToast(String(e));
    }
  };

  const refusal = outside ? t("diagram.destination.outside") : error !== null ? t(ERROR_KEYS[error]) : null;

  return (
    <div className="flex flex-col gap-1.5">
      {/* The button sits outside the label: inside it, its text would be part of the field's name. */}
      <label htmlFor={inputId} className="text-relaxed text-[var(--cf-text)]">
        {t("diagram.destination.label")}
      </label>
      <div className="flex items-center gap-2">
        <input
          id={inputId}
          value={value}
          list={listId}
          disabled={disabled}
          onChange={(e) => {
            setOutside(false);
            onChange(e.target.value);
          }}
          placeholder={t("diagram.destination.rootPlaceholder")}
          className="cf-focusable min-w-0 flex-1 rounded-control border border-[var(--cf-border)] bg-[var(--cf-bg)] px-2 py-1.5 text-body text-[var(--cf-text)] outline-none"
        />
        <Button type="button" icon={FolderOpen} disabled={disabled} onClick={() => void pick()}>
          {t("diagram.destination.pick")}
        </Button>
      </div>
      <datalist id={listId}>
        {folders.map((folder) => (
          <option key={folder} value={folder} />
        ))}
      </datalist>
      {refusal === null ? (
        <span className="text-badge text-[var(--cf-text-muted)]">{t("diagram.destination.hint")}</span>
      ) : (
        <p role="alert" className="text-body text-[var(--cf-danger)]">
          {refusal}
        </p>
      )}
    </div>
  );
}
