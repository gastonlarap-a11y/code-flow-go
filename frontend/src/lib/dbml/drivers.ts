import type { DbmlConnection, DbmlDriver } from "../../types/domain";
import type { TranslationKey } from "../i18n/translations";

/**
 * The label each database engine is listed under, and its default port — null for the one engine
 * that is a file rather than a server.
 *
 * Shared by the connections view, which edits connections, and the schema importer's picker, which
 * only names them: one table, so a driver added to `DBML_DRIVERS` cannot be labelled in one and
 * missing from the other.
 */
export const DRIVERS: Record<DbmlDriver, { label: TranslationKey; defaultPort: number | null }> = {
  postgres: { label: "dbml.db.postgres", defaultPort: 5432 },
  sqlserver: { label: "dbml.db.sqlserver", defaultPort: 1433 },
  mysql: { label: "dbml.db.mysql", defaultPort: 3306 },
  sqlite: { label: "dbml.db.sqlite", defaultPort: null },
  // InterSystems IRIS: 1972 is its superserver, the port ODBC connects to (DBML-030).
  iris: { label: "dbml.db.iris", defaultPort: 1972 },
};

/** Where a saved connection points, in one line: the file for SQLite, host:port/database otherwise. */
export function whereOf(connection: DbmlConnection): string {
  if (connection.driver === "sqlite") return connection.file_path ?? "";
  const host = connection.host ?? "";
  const port = connection.port === null ? "" : `:${connection.port}`;
  const database = connection.database ? `/${connection.database}` : "";
  return `${host}${port}${database}`;
}
