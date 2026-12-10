import { useId, useState } from "react";
import { Boxes } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { drawClassDiagram } from "../../lib/archify/classDiagram";
import { ARCHIFY_FOLDER } from "../../lib/archify/documents";
import { showArchifyDocument } from "../../lib/archify/save";
import { knownFolders, normalizeFolder, type FolderError } from "../../lib/documentPath";
import { useDiagramStore } from "../../state/diagramStore";
import { useLanguageStore, useT } from "../../state/languageStore";
import { useToastStore } from "../../state/toastStore";
import { DestinationField } from "./DestinationField";

/**
 * Draws the class diagram of a part of the repository (ARCHIFY-006) and says where to keep it
 * (DIAG-021). Opened from the diagram editor's *New*, and from the map with what is picked there
 * already written as the scope (DIAG-022).
 *
 * What the backend refuses — a scope with no types, a build without grammars, Archify's own
 * complaint — is shown here rather than in a toast: the scope that caused it is still in the field.
 * Which is why the dialog cannot be closed while it draws: closed, a refusal would be said nowhere.
 */
export function ClassDiagramDialog({
  rootPath,
  projectName,
  scope: initialScope = "",
  onClose,
}: {
  rootPath: string;
  projectName: string;
  /** What the diagram is of when the dialog opens: a file, a folder, or `""` for the repository. */
  scope?: string;
  onClose: () => void;
}) {
  const t = useT();
  const language = useLanguageStore((s) => s.language);
  const documents = useDiagramStore((s) => s.documents);
  const [scope, setScope] = useState(initialScope);
  const [folder, setFolder] = useState(ARCHIFY_FOLDER);
  const [invalid, setInvalid] = useState<FolderError | null>(null);
  const [refusal, setRefusal] = useState<string | null>(null);
  const [drawing, setDrawing] = useState(false);
  const hintId = useId();

  const draw = async () => {
    const destination = normalizeFolder(folder);
    if (!destination.ok) {
      setInvalid(destination.reason);
      return;
    }
    // The scope is a path of the project as the map spells one: `/`-separated, no slash at its ends.
    const of = scope.trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
    setDrawing(true);
    setRefusal(null);
    try {
      const path = await drawClassDiagram({ rootPath, projectName, scope: of, language, folder: destination.folder });
      useToastStore.getState().pushToast(t("codemap.map.classDiagramSaved", { path }), "success");
      showArchifyDocument(rootPath, path);
      onClose();
    } catch (e) {
      setRefusal(e instanceof Error ? e.message : String(e));
    } finally {
      setDrawing(false);
    }
  };

  return (
    <Modal
      title="diagram.classes.title"
      subtitle={t("diagram.classes.subtitle", { project: projectName })}
      icon={Boxes}
      size="sm"
      dismissible={!drawing}
      onClose={onClose}
    >
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          void draw();
        }}
      >
        <div className="flex flex-col gap-1.5">
          <label className="flex flex-col gap-1.5">
            <span className="text-relaxed text-[var(--cf-text)]">{t("diagram.classes.scopeLabel")}</span>
            <input
              autoFocus
              value={scope}
              disabled={drawing}
              onChange={(e) => {
                setScope(e.target.value);
                setRefusal(null);
              }}
              placeholder={t("diagram.classes.scopePlaceholder")}
              aria-describedby={hintId}
              className="cf-focusable w-full rounded-control border border-[var(--cf-border)] bg-[var(--cf-bg)] px-2 py-1.5 text-body text-[var(--cf-text)] outline-none"
            />
          </label>
          <span id={hintId} className="text-badge text-[var(--cf-text-muted)]">
            {t("diagram.classes.scopeHint")}
          </span>
        </div>

        <DestinationField
          rootPath={rootPath}
          value={folder}
          onChange={(next) => {
            setFolder(next);
            setInvalid(null);
          }}
          folders={knownFolders(documents, [ARCHIFY_FOLDER])}
          error={invalid}
          disabled={drawing}
        />

        {refusal !== null && (
          <p role="alert" className="text-body text-[var(--cf-danger)]">
            {refusal}
          </p>
        )}

        <div className="flex justify-end gap-2">
          <Button variant="secondary" type="button" onClick={onClose} disabled={drawing}>
            {t("diagram.cancel")}
          </Button>
          <Button variant="primary" type="submit" icon={Boxes} pending={drawing}>
            {t("diagram.classes.run")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
