import type { DbmlConnection, DbmlDriver } from "../../types/domain";

/** A connection being edited. Distinct from the saved shape by carrying a password. */
export interface Draft {
  id: string | null;
  workspaceId: string;
  name: string;
  driver: DbmlDriver;
  host: string;
  port: string;
  database: string;
  username: string;
  filePath: string;
  useTls: boolean;
  readOnly: boolean;
  /** The schemas it reads, `[]` for every one (DBB-015). Sent only when the dialog changed it. */
  schemas: string[];
  password: string;
}

/** A new connection, in the workspace it is created from. */
export function emptyDraft(workspaceId: string): Draft {
  return {
    id: null,
    workspaceId,
    name: "",
    driver: "postgres",
    host: "localhost",
    port: "5432",
    database: "",
    username: "",
    filePath: "",
    useTls: false,
    // A new connection starts writable: the mark is something one sets on a database worth
    // protecting. Connections saved before the browser existed start protected (DBB-002).
    readOnly: false,
    schemas: [],
    password: "",
  };
}

export function draftOf(connection: DbmlConnection): Draft {
  return {
    id: connection.id,
    workspaceId: connection.workspace_id,
    name: connection.name,
    driver: connection.driver,
    host: connection.host ?? "",
    port: connection.port === null ? "" : String(connection.port),
    database: connection.database ?? "",
    username: connection.username ?? "",
    filePath: connection.file_path ?? "",
    useTls: connection.use_tls,
    readOnly: connection.read_only,
    schemas: connection.schemas,
    // Always blank: the backend cannot return it, and a placeholder that looks like a password
    // would invite somebody to "clear" it (DBML-024).
    password: "",
  };
}
