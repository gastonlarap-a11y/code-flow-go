import { dbmlDeleteConnection, dbmlSaveConnection } from "../../lib/ipc/commands";
import { confirmAction } from "../../state/confirmStore";
import { useDbBrowserStore } from "../../state/dbBrowserStore";
import { translate } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";
import type { DbmlConnection, NewDbmlConnection } from "../../types/domain";

/**
 * What both the connection dialog and the tree's menu do to a saved connection (DBML-023, DBB-013).
 * Each answers whether it happened; a refusal or a failure is already on screen.
 */

/** Deletes a connection after asking, with its password, its saved consoles and its open tabs. */
export async function deleteConnection(connection: Pick<DbmlConnection, "id" | "name">): Promise<boolean> {
  const t = translate;
  if (!(await confirmAction(t("dbml.db.deleteConfirm", { name: connection.name }), true, t("dbml.db.delete")))) return false;
  try {
    await dbmlDeleteConnection(connection.id);
    useDbBrowserStore.getState().forgetConnection(connection.id);
    return true;
  } catch (e) {
    pushErrorToast(String(e));
    return false;
  }
}

/** The save that changes one thing about a saved connection: the password left blank keeps it. */
function resave(connection: DbmlConnection, patch: Partial<NewDbmlConnection>) {
  return dbmlSaveConnection({
    id: connection.id,
    workspace_id: connection.workspace_id,
    name: connection.name,
    driver: connection.driver,
    host: connection.host,
    port: connection.port,
    database: connection.database,
    username: connection.username,
    file_path: connection.file_path,
    use_tls: connection.use_tls,
    read_only: connection.read_only,
    password: null,
    ...patch,
  });
}

/**
 * Moves a connection to another workspace. The same save the dialog makes, with the other
 * workspace's id and the password left blank — which keeps the stored one, filed under the id that
 * does not change.
 */
export async function moveConnection(connection: DbmlConnection, workspaceId: string): Promise<boolean> {
  try {
    await resave(connection, { workspace_id: workspaceId });
    return true;
  } catch (e) {
    pushErrorToast(String(e));
    return false;
  }
}

/**
 * Saves the schemas a connection reads (DBB-015), `[]` for every one, and reads its schema again
 * with them. The save starts Go's state for the connection over, so the read is a fresh one.
 */
export async function pickSchemas(connection: DbmlConnection, schemas: string[]): Promise<DbmlConnection | null> {
  try {
    const saved = await resave(connection, { schemas });
    void useDbBrowserStore.getState().loadSchema(connection.id);
    return saved;
  } catch (e) {
    pushErrorToast(String(e));
    return null;
  }
}
