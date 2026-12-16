import type { DbmlDriver } from "../../types/domain";

/**
 * A SQL script as the console reads it: where its statements start and end, and the tokens of one
 * (26-db-browser.md DBB-006, DBB-014).
 *
 * The rules are `backend/dbbrowse/sqlsplit.go`'s — strings, quoted names, line and block comments,
 * PostgreSQL's dollar quotes, MySQL's backslashes and back-ticks, SQL Server's brackets — so the
 * statement ⌘↵ picks here is the one Go would cut out of the same text. Go stays the authority on
 * what runs: this only chooses which text to send.
 */

export type TokenKind = "word" | "quoted" | "string" | "number" | "punct";

export interface Token {
  kind: TokenKind;
  text: string;
  start: number;
  end: number;
}

export interface Lexed {
  tokens: Token[];
  /** What the text ends inside of, when it ends before closing it. */
  open: "string" | "comment" | null;
}

/** Characters a bare name is made of. IRIS's system schemas start with `%`. */
function isWordStart(c: string, driver: DbmlDriver): boolean {
  return /[\p{L}_]/u.test(c) || (driver === "iris" && c === "%");
}
function isWordPart(c: string): boolean {
  return /[\p{L}\p{N}_$#%]/u.test(c);
}

/** A PostgreSQL dollar-quote opener at `i` (`$$` or `$tag$`), or "" for anything else (`$1`). */
function dollarTag(text: string, i: number): string {
  let end = i + 1;
  // A tag is letters and underscores, then digits too; `$1` is a parameter, not a tag.
  while (end < text.length && (/[\p{L}_]/u.test(text[end]!) || (end > i + 1 && /\p{N}/u.test(text[end]!)))) end++;
  return text[end] === "$" ? text.slice(i, end + 1) : "";
}

export function lex(text: string, driver: DbmlDriver): Lexed {
  const tokens: Token[] = [];
  let i = 0;
  const n = text.length;

  /** Passes a quoted run from `i`; answers where it ended and whether it was closed. */
  const quoted = (closing: string, backslash: boolean): [number, boolean] => {
    let j = i + 1;
    while (j < n) {
      const c = text[j]!;
      if (backslash && c === "\\") j += 2;
      else if (c === closing && text[j + 1] === closing) j += 2;
      else if (c === closing) return [j + 1, true];
      else j++;
    }
    return [n, false];
  };

  while (i < n) {
    const c = text[i]!;
    const next = text[i + 1];

    if (/\s/.test(c)) {
      i++;
    } else if ((c === "-" && next === "-") || (c === "#" && driver === "mysql")) {
      const end = text.indexOf("\n", i);
      if (end === -1) return { tokens, open: "comment" };
      i = end + 1;
    } else if (c === "/" && next === "*") {
      let depth = 1;
      let j = i + 2;
      while (j < n && depth > 0) {
        if (text[j] === "/" && text[j + 1] === "*") {
          depth++;
          j += 2;
        } else if (text[j] === "*" && text[j + 1] === "/") {
          depth--;
          j += 2;
        } else {
          j++;
        }
      }
      if (depth > 0) return { tokens, open: "comment" };
      i = j;
    } else if (c === "'") {
      const [end, closed] = quoted("'", driver === "mysql");
      tokens.push({ kind: "string", text: text.slice(i, end), start: i, end });
      if (!closed) return { tokens, open: "string" };
      i = end;
    } else if (c === '"' || (c === "`" && driver === "mysql") || (c === "[" && driver === "sqlserver")) {
      const closing = c === "[" ? "]" : c;
      const [end, closed] = quoted(closing, c === '"' && driver === "mysql");
      tokens.push({ kind: "quoted", text: text.slice(i, end), start: i, end });
      if (!closed) return { tokens, open: "string" };
      i = end;
    } else if (c === "$" && driver === "postgres" && dollarTag(text, i) !== "") {
      const tag = dollarTag(text, i);
      const close = text.indexOf(tag, i + tag.length);
      if (close === -1) {
        tokens.push({ kind: "string", text: text.slice(i), start: i, end: n });
        return { tokens, open: "string" };
      }
      const end = close + tag.length;
      tokens.push({ kind: "string", text: text.slice(i, end), start: i, end });
      i = end;
    } else if (isWordStart(c, driver)) {
      let j = i + 1;
      while (j < n && isWordPart(text[j]!)) j++;
      tokens.push({ kind: "word", text: text.slice(i, j), start: i, end: j });
      i = j;
    } else if (/\p{N}/u.test(c)) {
      let j = i + 1;
      while (j < n && /[\p{N}.]/u.test(text[j]!)) j++;
      tokens.push({ kind: "number", text: text.slice(i, j), start: i, end: j });
      i = j;
    } else {
      tokens.push({ kind: "punct", text: c, start: i, end: i + 1 });
      i++;
    }
  }
  return { tokens, open: null };
}

export interface Statement {
  start: number;
  end: number;
  text: string;
}

/** Every non-empty statement of a script, trimmed, in order. A comment alone is not one. */
export function statements(text: string, driver: DbmlDriver): Statement[] {
  const out: Statement[] = [];
  let first: Token | null = null;
  let last: Token | null = null;
  const flush = () => {
    if (first !== null && last !== null) out.push({ start: first.start, end: last.end, text: text.slice(first.start, last.end) });
    first = null;
    last = null;
  };
  for (const token of lex(text, driver).tokens) {
    if (token.kind === "punct" && token.text === ";") {
      flush();
      continue;
    }
    first ??= token;
    last = token;
  }
  flush();
  return out;
}

/**
 * The statement ⌘↵ runs with the caret at `offset`, as DataGrip picks it: the one the caret is in,
 * or else the last one that starts before it — so a caret after a statement's `;`, or on a blank line
 * below it, still runs it. Before the first statement, the first. Null when there is none.
 */
export function statementAt(text: string, offset: number, driver: DbmlDriver): Statement | null {
  const all = statements(text, driver);
  let chosen: Statement | null = all[0] ?? null;
  for (const statement of all) {
    if (statement.start <= offset) chosen = statement;
    else break;
  }
  return chosen;
}

/**
 * The raw text between the `;` before `offset` and the one at or after it — the statement being
 * typed, even when it has no word yet. Completion reads this, not `statementAt`, which would answer
 * the statement above an empty line.
 */
export function statementSpanAt(text: string, offset: number, driver: DbmlDriver): { start: number; end: number } {
  let start = 0;
  let end = text.length;
  for (const token of lex(text, driver).tokens) {
    if (token.kind !== "punct" || token.text !== ";") continue;
    if (token.start < offset) start = token.end;
    else {
      end = token.start;
      break;
    }
  }
  return { start, end };
}
