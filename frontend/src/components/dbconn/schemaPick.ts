import type { DbmlDriver } from "../../types/domain";

/**
 * Which schemas a connection reads (26-db-browser.md DBB-015), as the picker holds it: every schema,
 * or the ones checked. On the wire "every schema" is `[]`, so an empty pick — nothing checked — has
 * no spelling there and cannot be saved.
 */
export type SchemaPick = "all" | string[];

/** The three engines with more than one schema; MySQL reads its database, SQLite has none. */
export function hasSchemas(driver: DbmlDriver): boolean {
  return driver === "postgres" || driver === "sqlserver" || driver === "iris";
}

export function pickOf(schemas: string[]): SchemaPick {
  return schemas.length === 0 ? "all" : schemas;
}

/** What `dbml_save_connection` takes, or `null` when nothing is checked. */
export function wireOf(pick: SchemaPick): string[] | null {
  if (pick === "all") return [];
  return pick.length === 0 ? null : pick;
}

export function isChecked(pick: SchemaPick, name: string): boolean {
  return pick === "all" || pick.includes(name);
}

/** Checks or unchecks one schema of the ones listed. Every listed one checked is "all" again. */
export function toggle(pick: SchemaPick, name: string, listed: string[]): SchemaPick {
  const current = pick === "all" ? listed : pick;
  const next = current.includes(name) ? current.filter((n) => n !== name) : [...current, name];
  return listed.length > 0 && listed.every((n) => next.includes(n)) && next.every((n) => listed.includes(n)) ? "all" : next;
}

/**
 * The names the picker shows: those listed, and any picked one no longer listed — a schema dropped
 * or emptied since — so it can still be unchecked. Case-insensitive name order.
 */
export function shownNames(listed: string[], pick: SchemaPick): string[] {
  const names = new Set(listed);
  if (pick !== "all") for (const name of pick) names.add(name);
  return [...names].sort((a, b) => a.localeCompare(b, undefined, { sensitivity: "base" }));
}
