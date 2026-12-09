import { useState } from "react";
import { FolderInput } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import * as api from "../../lib/ipc/commands";
import { documentFolder, documentName, knownFolders, normalizeFolder, type FolderError } from "../../lib/documentPath";
import { ARCHIFY_FOLDER } from "../../lib/archify/documents";
import { useDiagramStore } from "../../state/diagramStore";
import { useT } from "../../state/languageStore";
import { DestinationField } from "./DestinationField";

/**
 * Moves the open document to another folder of the project (DIAG-021).
 *
 * The move is the Editor's own `move_path`, which refuses to write over a document of the same name
 * and to leave the project; what it refuses is shown here, under the field. It moves into a folder
 * that exists, so a folder typed for the first time is created before it.
 *
 * While the field names the folder the document is already in there is nothing to move, and the
 * button says so by being off: `move_path` answers that as a success, which would read as a move.
 */
export function MoveDocumentModal({
  rootPath,
  path,
  onMoved,
  onClose,
}: {
  rootPath: string;
  path: string;
  /** Called with where the document is now. */
  onMoved: (path: string) => void;
  onClose: () => void;
}) {
  const t = useT();
  const documents = useDiagramStore((s) => s.documents);
  const current = documentFolder(path) ?? "";
  const [folder, setFolder] = useState(current);
  const [invalid, setInvalid] = useState<FolderError | null>(null);
  const [refusal, setRefusal] = useState<string | null>(null);
  const [moving, setMoving] = useState(false);
  const typed = normalizeFolder(folder);
  const unchanged = typed.ok && typed.folder === current;

  const submit = async () => {
    const destination = normalizeFolder(folder);
    if (!destination.ok) {
      setInvalid(destination.reason);
      return;
    }
    if (destination.folder === current) return;
    setMoving(true);
    setRefusal(null);
    try {
      if (destination.folder !== "") {
        // Asked rather than assumed: `create_dir` refuses a folder that is already there.
        const exists = await api.listDir(rootPath, destination.folder).then(
          () => true,
          () => false,
        );
        if (!exists) await api.createDir(rootPath, destination.folder);
      }
      onMoved(await api.movePath(rootPath, path, destination.folder));
      onClose();
    } catch (e) {
      setRefusal(e instanceof Error ? e.message : String(e));
    } finally {
      setMoving(false);
    }
  };

  return (
    <Modal title="diagram.moveTitle" subtitle={documentName(path)} icon={FolderInput} size="sm" onClose={onClose}>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <DestinationField
          rootPath={rootPath}
          value={folder}
          onChange={(next) => {
            setFolder(next);
            setInvalid(null);
            setRefusal(null);
          }}
          folders={knownFolders(documents, [ARCHIFY_FOLDER])}
          error={invalid}
          disabled={moving}
        />
        {refusal !== null && (
          <p role="alert" className="text-body text-[var(--cf-danger)]">
            {refusal}
          </p>
        )}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" type="button" onClick={onClose}>
            {t("diagram.cancel")}
          </Button>
          <Button variant="primary" type="submit" pending={moving} disabled={unchanged}>
            {t("diagram.move")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
