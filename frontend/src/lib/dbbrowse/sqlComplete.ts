import type { DbmlDriver, DbmlSchemaSnapshot, DbmlSnapshotColumn, DbmlSnapshotTable } from "../../types/domain";
import { lex, statementSpanAt, type Token } from "./sqlLex";
import { functionsFor, keywordsFor, RESERVED } from "./sqlKeywords";

/**
 * The SQL console's completion, from the schema the explorer already read (26-db-browser.md
 * DBB-014). Nothing here goes to Go or to the database: a keystroke costs a scan of the statement
 * the caret is in and a filter over names held in memory.
 *
 * It is a reading of the statement's shape, not a SQL parser. Where the shape says a table goes it
 * offers tables, where a column goes the columns of the tables the statement names, after `x.` the
 * columns of what `x` stands for. Where it cannot tell, it offers keywords rather than guess names.
 */

interface IndexedTable {
  table: DbmlSnapshotTable;
  lower: string;
  schemaLower: string;
}

export interface SqlIndex {
  tables: IndexedTable[];
  bySchema: Map<string, IndexedTable[]>;
  byName: Map<string, IndexedTable[]>;
  byQualified: Map<string, IndexedTable>;
  schemas: string[];
}

const indexes = new WeakMap<DbmlSchemaSnapshot, SqlIndex>();

/** The maps completion reads, built once per schema read and kept as long as that read is. */
export function indexOf(snapshot: DbmlSchemaSnapshot): SqlIndex {
  const known = indexes.get(snapshot);
  if (known) return known;

  const tables = snapshot.tables
    .map((table) => ({ table, lower: table.name.toLowerCase(), schemaLower: table.schema.toLowerCase() }))
    .sort((a, b) => a.lower.localeCompare(b.lower));
  const bySchema = new Map<string, IndexedTable[]>();
  const byName = new Map<string, IndexedTable[]>();
  const byQualified = new Map<string, IndexedTable>();
  const schemas = new Map<string, string>();
  for (const entry of tables) {
    push(bySchema, entry.schemaLower, entry);
    push(byName, entry.lower, entry);
    byQualified.set(`${entry.schemaLower}.${entry.lower}`, entry);
    schemas.set(entry.schemaLower, entry.table.schema);
  }
  const index = { tables, bySchema, byName, byQualified, schemas: [...schemas.values()].sort((a, b) => a.localeCompare(b)) };
  indexes.set(snapshot, index);
  return index;
}

function push<T>(map: Map<string, T[]>, key: string, value: T) {
  const list = map.get(key);
  if (list) list.push(value);
  else map.set(key, [value]);
}

export type SuggestionKind = "column" | "table" | "schema" | "function" | "keyword";

export interface Suggestion {
  label: string;
  kind: SuggestionKind;
  /** The column's type, the table's schema. */
  detail: string;
  /** What replaces the word being typed: quoted, or qualified, when the engine needs it. */
  insert: string;
}

export interface Completion {
  items: Suggestion[];
  /** More matched than were sent: the editor asks again as the word grows. */
  incomplete: boolean;
}

/** How many suggestions one answer carries. A filter over thousands of names is cheap; a list of them is not. */
export const MAX_SUGGESTIONS = 200;

/** The schemas a name resolves to unqualified, per engine — a table there is inserted bare. */
const DEFAULT_SCHEMAS = new Set(["public", "dbo", "sqluser", "main"]);
/** After these a table name goes. */
const TABLE_WORDS = new Set(["FROM", "JOIN", "UPDATE", "INTO", "TABLE", "DESCRIBE"]);
/** After these a column (or an expression) goes. */
const COLUMN_WORDS = new Set(["SELECT", "WHERE", "ON", "AND", "OR", "SET", "BY", "HAVING", "WHEN", "THEN", "ELSE", "NOT", "DISTINCT", "RETURNING"]);
const COLUMN_PUNCT = new Set([",", "(", "=", "<", ">", "+", "-", "*", "/", "!"]);
/** The words that open a clause: the one a comma belongs to. */
const CLAUSE_WORDS = new Set([...TABLE_WORDS, ...COLUMN_WORDS, "GROUP", "ORDER", "VALUES", "LIMIT"]);

const EMPTY: Completion = { items: [], incomplete: false };

export function complete(index: SqlIndex | null, text: string, offset: number, driver: DbmlDriver): Completion {
  const span = statementSpanAt(text, offset, driver);
  const before = text.slice(span.start, offset);
  const lexed = lex(before, driver);
  // Inside a string or a comment nothing is a name.
  if (lexed.open !== null) return EMPTY;

  const tokens = [...lexed.tokens];
  let prefix = "";
  const last = tokens.at(-1);
  if (last && last.kind === "word" && last.end === before.length) {
    prefix = last.text;
    tokens.pop();
  }

  const qualifier = qualifierBefore(tokens, before.length - prefix.length);
  const refs = index ? tableRefs(lex(text.slice(span.start, span.end), driver).tokens, index) : [];
  const out = new Collector(prefix);

  if (qualifier !== null) {
    if (index === null) return EMPTY;
    for (const column of columnsOf(qualifier, refs, index)) out.column(column, driver);
    // `schema.` lists that schema's tables.
    if (qualifier.length === 1) {
      for (const entry of index.bySchema.get(qualifier[0]!) ?? []) out.add(entry.table.name, "table", entry.table.schema, quote(entry.table.name, driver));
    }
    return out.done();
  }

  const previous = tokens.at(-1);
  const word = previous?.kind === "word" ? previous.text.toUpperCase() : null;
  const punct = previous?.kind === "punct" ? previous.text : null;

  if ((word !== null && TABLE_WORDS.has(word)) || (punct === "," && clauseOf(tokens) === "FROM")) {
    if (index === null) return EMPTY;
    const single = index.schemas.length === 1;
    for (const entry of index.tables) {
      const qualified = !single && !DEFAULT_SCHEMAS.has(entry.schemaLower);
      const name = quote(entry.table.name, driver);
      out.add(entry.table.name, "table", entry.table.schema, qualified ? `${quote(entry.table.schema, driver)}.${name}` : name);
    }
    for (const schema of index.schemas) out.add(schema, "schema", "schema", quote(schema, driver));
    return out.done();
  }

  if (previous === undefined || (word !== null && COLUMN_WORDS.has(word)) || (punct !== null && COLUMN_PUNCT.has(punct))) {
    if (previous !== undefined) {
      for (const ref of refs) for (const column of ref.entry.table.columns) out.column(column, driver);
      for (const name of functionsFor(driver)) out.add(name, "function", "function", name);
    }
  }
  for (const name of keywordsFor(driver)) out.add(name, "keyword", "", name);
  return out.done();
}

/** Gathers what matches the typed prefix, in the order offered, up to the cap. */
class Collector {
  private readonly lower: string;
  private readonly items: Suggestion[] = [];
  private readonly seen = new Set<string>();
  private matched = 0;

  constructor(prefix: string) {
    this.lower = prefix.toLowerCase();
  }

  add(label: string, kind: SuggestionKind, detail: string, insert: string) {
    if (!label.toLowerCase().startsWith(this.lower)) return;
    const key = `${kind}:${label}`;
    if (this.seen.has(key)) return;
    this.seen.add(key);
    this.matched++;
    if (this.items.length < MAX_SUGGESTIONS) this.items.push({ label, kind, detail, insert });
  }

  column(column: DbmlSnapshotColumn, driver: DbmlDriver) {
    this.add(column.name, "column", column.pk ? `${column.type} · PK` : column.type, quote(column.name, driver));
  }

  done(): Completion {
    return { items: this.items, incomplete: this.matched > this.items.length };
  }
}

/** `a.` or `schema.table.` right before the word being typed: its parts, unquoted and lower-case. */
function qualifierBefore(tokens: Token[], at: number): string[] | null {
  const dot = tokens.at(-1);
  if (!dot || dot.kind !== "punct" || dot.text !== "." || dot.end !== at) return null;
  const parts: string[] = [];
  let i = tokens.length - 2;
  while (i >= 0) {
    const token = tokens[i]!;
    if (token.kind !== "word" && token.kind !== "quoted") break;
    parts.unshift(unquote(token.text).toLowerCase());
    const joint = tokens[i - 1];
    if (parts.length === 2 || !joint || joint.kind !== "punct" || joint.text !== "." || joint.end !== token.start) break;
    i -= 2;
  }
  return parts.length > 0 ? parts : null;
}

interface TableRef {
  alias: string | null;
  entry: IndexedTable;
}

/** The tables a statement names after FROM, JOIN, UPDATE or INTO, with their aliases. */
function tableRefs(tokens: Token[], index: SqlIndex): TableRef[] {
  const refs: TableRef[] = [];
  let i = 0;
  while (i < tokens.length) {
    const token = tokens[i]!;
    const opener = token.kind === "word" ? token.text.toUpperCase() : null;
    if (opener === null || !TABLE_WORDS.has(opener)) {
      i++;
      continue;
    }
    i++;
    // A FROM may list several, separated by commas.
    for (;;) {
      const [ref, next] = readRef(tokens, i, index);
      i = next;
      if (ref) refs.push(ref);
      if (opener === "FROM" && tokens[i]?.kind === "punct" && tokens[i]?.text === ",") i++;
      else break;
    }
  }
  return refs;
}

function readRef(tokens: Token[], start: number, index: SqlIndex): [TableRef | null, number] {
  let i = start;
  const names: string[] = [];
  while (tokens[i] && (tokens[i]!.kind === "word" || tokens[i]!.kind === "quoted")) {
    if (tokens[i]!.kind === "word" && RESERVED.has(tokens[i]!.text.toUpperCase())) break;
    names.push(unquote(tokens[i]!.text).toLowerCase());
    i++;
    if (tokens[i]?.kind === "punct" && tokens[i]?.text === ".") i++;
    else break;
  }
  if (names.length === 0) return [null, i];
  const entry = resolve(names, index);

  let alias: string | null = null;
  if (tokens[i]?.kind === "word" && tokens[i]!.text.toUpperCase() === "AS") i++;
  const candidate = tokens[i];
  if (candidate && (candidate.kind === "quoted" || (candidate.kind === "word" && !RESERVED.has(candidate.text.toUpperCase())))) {
    alias = unquote(candidate.text).toLowerCase();
    i++;
  }
  return [entry ? { alias, entry } : null, i];
}

/** A table by `name` or `schema.name`; unqualified, the one in a default schema first. */
function resolve(names: string[], index: SqlIndex): IndexedTable | null {
  if (names.length >= 2) return index.byQualified.get(`${names.at(-2)}.${names.at(-1)}`) ?? null;
  const found = index.byName.get(names[0]!) ?? [];
  return found.find((entry) => DEFAULT_SCHEMAS.has(entry.schemaLower)) ?? found[0] ?? null;
}

/** The columns `x.` or `schema.table.` stands for: an alias first, then a table of the statement, then any table. */
function columnsOf(qualifier: string[], refs: TableRef[], index: SqlIndex): DbmlSnapshotColumn[] {
  if (qualifier.length === 2) return index.byQualified.get(qualifier.join("."))?.table.columns ?? [];
  const name = qualifier[0]!;
  const ref = refs.find((r) => r.alias === name) ?? refs.find((r) => r.alias === null && r.entry.lower === name);
  if (ref) return ref.entry.table.columns;
  if (index.bySchema.has(name)) return [];
  return resolve([name], index)?.table.columns ?? [];
}

/** The clause the tokens end in: the last clause word, upper-case. */
function clauseOf(tokens: Token[]): string | null {
  for (let i = tokens.length - 1; i >= 0; i--) {
    const token = tokens[i]!;
    if (token.kind === "word" && CLAUSE_WORDS.has(token.text.toUpperCase())) return token.text.toUpperCase();
  }
  return null;
}

function unquote(name: string): string {
  const first = name[0];
  if ((first === '"' || first === "`") && name.endsWith(first) && name.length >= 2) return name.slice(1, -1).replaceAll(first + first, first);
  if (first === "[" && name.endsWith("]")) return name.slice(1, -1).replaceAll("]]", "]");
  return name;
}

/** A name as the engine reads it: bare when it can be, otherwise in that engine's quotes. */
export function quote(name: string, driver: DbmlDriver): string {
  const bare = driver === "iris" ? /^[%A-Za-z_][A-Za-z0-9_$#]*$/ : /^[A-Za-z_][A-Za-z0-9_$#]*$/;
  if (bare.test(name) && !RESERVED.has(name.toUpperCase())) return name;
  if (driver === "sqlserver") return `[${name.replaceAll("]", "]]")}]`;
  if (driver === "mysql") return `\`${name.replaceAll("`", "``")}\``;
  return `"${name.replaceAll('"', '""')}"`;
}
