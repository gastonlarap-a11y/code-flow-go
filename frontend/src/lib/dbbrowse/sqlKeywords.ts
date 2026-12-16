import type { DbmlDriver } from "../../types/domain";

/** The SQL words the console offers where no name fits (26-db-browser.md DBB-014). */
const COMMON_KEYWORDS = [
  "SELECT", "FROM", "WHERE", "AND", "OR", "NOT", "NULL", "IS", "IN", "EXISTS", "BETWEEN", "LIKE",
  "AS", "ON", "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "OUTER", "CROSS", "GROUP", "BY", "ORDER",
  "ASC", "DESC", "HAVING", "DISTINCT", "UNION", "ALL", "INSERT", "INTO", "VALUES", "UPDATE", "SET",
  "DELETE", "CREATE", "TABLE", "VIEW", "INDEX", "ALTER", "ADD", "DROP", "COLUMN", "PRIMARY", "KEY",
  "FOREIGN", "REFERENCES", "DEFAULT", "CASE", "WHEN", "THEN", "ELSE", "END", "WITH", "TRUNCATE",
  "BEGIN", "COMMIT", "ROLLBACK",
];

const KEYWORDS_BY_DRIVER: Record<DbmlDriver, string[]> = {
  postgres: ["LIMIT", "OFFSET", "RETURNING", "ILIKE", "ON CONFLICT", "EXPLAIN", "ANALYZE"],
  mysql: ["LIMIT", "OFFSET", "SHOW", "DESCRIBE", "EXPLAIN"],
  sqlite: ["LIMIT", "OFFSET", "PRAGMA", "EXPLAIN"],
  sqlserver: ["TOP", "OFFSET", "FETCH", "NEXT", "ROWS", "ONLY", "OUTPUT", "NOLOCK"],
  iris: ["TOP", "LIMIT", "OFFSET", "%ID", "%NOLOCK", "%EXACT", "%SQLUPPER"],
};

const COMMON_FUNCTIONS = [
  "COUNT", "SUM", "AVG", "MIN", "MAX", "COALESCE", "NULLIF", "CAST", "UPPER", "LOWER", "TRIM",
  "LENGTH", "SUBSTRING", "ROUND", "ABS", "CURRENT_DATE", "CURRENT_TIMESTAMP",
];

const FUNCTIONS_BY_DRIVER: Record<DbmlDriver, string[]> = {
  postgres: ["NOW", "STRING_AGG", "TO_CHAR", "DATE_TRUNC", "GENERATE_SERIES", "JSONB_AGG"],
  mysql: ["NOW", "GROUP_CONCAT", "DATE_FORMAT", "IFNULL", "CONCAT"],
  sqlite: ["DATETIME", "STRFTIME", "IFNULL", "GROUP_CONCAT"],
  sqlserver: ["GETDATE", "ISNULL", "DATEADD", "DATEDIFF", "STRING_AGG", "CONVERT", "LEN"],
  iris: ["GETDATE", "NOW", "ISNULL", "NVL", "DATEADD", "DATEDIFF", "TO_CHAR", "LIST", "$PIECE", "$EXTRACT", "$LENGTH"],
};

export function keywordsFor(driver: DbmlDriver): readonly string[] {
  return [...COMMON_KEYWORDS, ...KEYWORDS_BY_DRIVER[driver]];
}

export function functionsFor(driver: DbmlDriver): readonly string[] {
  return [...COMMON_FUNCTIONS, ...FUNCTIONS_BY_DRIVER[driver]];
}

/** Every keyword of every engine, upper-case: what an alias can never be. */
export const RESERVED = new Set([...COMMON_KEYWORDS, ...Object.values(KEYWORDS_BY_DRIVER).flat()]);
