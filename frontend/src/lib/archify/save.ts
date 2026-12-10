import * as api from "../ipc/commands";
import { useDiagramStore } from "../../state/diagramStore";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { ARCHIFY_FOLDER, archifyDocumentPath, archifySlug } from "./documents";

/** How many `-2`, `-3`… a document's name is tried with before giving up. */
const MAX_NAME_ATTEMPTS = 20;

/**
 * Writes an Archify document into the repository as `<folder>/<name>-<type>.archify.json`, under a
 * name no document has yet, and answers where (ARCHIFY-005). The folder is the one the person
 * chose (DIAG-021), `codemap` when they chose none and `""` for the project's root; one that does
 * not exist is created with the file. Never overwrites: the names already taken are read first —
 * compared without case, as the file systems this runs on compare them — and `create_file` itself
 * refuses an existing file.
 */
export async function saveArchifyDocument(
  rootPath: string,
  name: string,
  diagramType: string,
  document: string,
  folder: string = ARCHIFY_FOLDER,
): Promise<string> {
  const taken = new Set((await api.diagramListDocuments(rootPath)).map((path) => path.toLowerCase()));
  const slug = archifySlug(name);
  for (let attempt = 1; attempt <= MAX_NAME_ATTEMPTS; attempt++) {
    const path = archifyDocumentPath(slug, diagramType, attempt, folder);
    if (taken.has(path.toLowerCase())) continue;
    await api.createFile(rootPath, path);
    await api.writeFileText(rootPath, path, document);
    return path;
  }
  throw new Error(`${archifyDocumentPath(slug, diagramType, 1, folder)}: every name up to -${MAX_NAME_ATTEMPTS} is taken`);
}

/**
 * Opens a document in the diagram editor, which loads the folder first and then shows it — when
 * the project it was saved into is the one on screen (DIAG-019).
 *
 * A diagram a model draws outlives the dialog that asked for it (ARCHIFY-007), and the person may
 * be in another project by the time it is ready. Its path means nothing there: opening it would
 * take them out of what they are doing to show a file that project does not have. The toast that
 * said where it was saved has already told them.
 */
export function showArchifyDocument(rootPath: string, path: string): void {
  if (useWorkspaceStore.getState().activeProject()?.local_path !== rootPath) return;
  useDiagramStore.getState().openWhenShown(path);
  useUiStore.getState().setActiveView("diagram");
}
