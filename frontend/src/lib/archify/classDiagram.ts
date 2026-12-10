import * as api from "../ipc/commands";
import { ARCHIFY_FOLDER } from "./documents";
import { saveArchifyDocument } from "./save";

/**
 * Draws the class diagram of a scope — a file, a folder, or `""` for the repository — and saves it
 * (ARCHIFY-006), answering where. One function because two places ask for it: the diagram editor's
 * *New* and the map's shortcut (DIAG-022).
 *
 * The document is named after what it is of: the last part of the scope, or the project.
 */
export async function drawClassDiagram(request: {
  rootPath: string;
  projectName: string;
  scope: string;
  language: string;
  folder?: string;
}): Promise<string> {
  const { rootPath, projectName, scope, language, folder = ARCHIFY_FOLDER } = request;
  const diagram = await api.archifyClassDiagram(rootPath, scope, language);
  const name = scope === "" ? projectName : scope.slice(scope.lastIndexOf("/") + 1);
  return saveArchifyDocument(rootPath, name, "class", diagram.document, folder);
}
