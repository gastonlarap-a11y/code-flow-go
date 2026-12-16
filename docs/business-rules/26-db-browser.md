# 26 — The table browser

Tools → DB connections used to hold connections only for the schema designer to read a schema out
of (`15-dbml.md` DBML-023). This document is what was added to it after 4.0.2. With it, a
connection's tables can be opened, read, filtered, followed by their keys, edited and queried, the
way DataGrip and DBeaver do it.

**This document is not a port.** There is no C# original, no `BUG-*` to preserve and no
`AMBIGUOUS-*` to resolve. Every rule below was decided here.

- **DataGrip:** its ideas — the explorer tree, the WHERE bar, a count only on demand, "copy as",
  the query console — come from its public documentation and its visible behaviour. Its licence
  forbids decompiling it, and it was not decompiled.
- **DBeaver:** following a foreign key — a link icon in the cell, ⌘+click, Back/Forward — and
  pending edits saved together come from its documented data editor.

## Scope

- `backend/dbbrowse/`:
  - `rows.go` — a page, a count;
  - `apply.go` — the grid's save;
  - `console.go` — the SQL console;
  - `sqlsplit.go` — splitting a script and telling reads from writes;
  - `dialect.go` — quoting, parameters, paging and the text of a value, per engine (five since
    InterSystems IRIS, `15-dbml.md` DBML-030);
  - `browser.go` — the link, the schema cache, the two transactions.
- `backend/dbml/browsing.go` — what `dbbrowse` borrows from the importer: opening a connection,
  reading its schema, the error scrub.
- `backend/dbml/store.go`, `backend/storage/migrations.go` — the read-only mark (DBB-002).
- `frontend/src/components/dbconn/`:
  - `DbConnectionsView.tsx` — the tree, the tabs and the empty panel (DBB-013);
  - `ConnectionModal.tsx` — the connection dialog;
  - `DbExplorer.tsx`;
  - `TableGrid.tsx`;
  - `ResultTable.tsx`;
  - `SqlConsole.tsx`;
  - `ChangesPreviewModal.tsx`.
- `frontend/src/lib/dbbrowse/`:
  - `fkNav.ts`, `history.ts` — following keys;
  - `pendingChanges.ts` — unsaved edits;
  - `copyAs.ts`;
  - `failureText.ts`.
- `frontend/src/state/dbBrowserStore.ts` — the open tabs and the schemas read.

## Commands

| Command | Caller parameters | Returns |
|---|---|---|
| `db_browse_rows` | `connectionId`, `request: DbBrowseRequest`, `refreshSchema: bool` | `DbPage` — DBB-001 |
| `db_count_rows` | `connectionId`, `request: DbBrowseRequest` | `number` — DBB-001 |
| `db_apply_changes` | `connectionId`, `table: DbTableRef`, `changes: DbChanges`, `dryRun: bool` | `DbApplyResult` — DBB-008 |
| `db_run_sql` | `connectionId`, `sql`, `confirmed: bool` | `DbConsoleResult` — DBB-006 |

- Every error goes through `dbml.CommandError`:
  - a connection that cannot be reached is `DB_CONNECTION_REFUSED: ` followed by the driver's
    words, scrubbed of the password (DBML-024);
  - anything else is the plain message.
- Each command opens the connection, does its work and closes it, with the importer's settings:
  - no pooling: one open link, none idle;
  - 30 s per query.

---

## Rules

### DBB-001 A page at a time, numbered by its place in the table
**Implementation**: `backend/dbbrowse/rows.go` (`Browse`, `Count`) · `TableGrid.tsx` ·
`ResultTable.tsx`
**Behaviour**:
- **Paging.** Rows come 200 to a page; a request may ask for up to 1 000.
  - `Browse` asks for one row more than the page and drops it. That says whether there is a next
    page without counting the table.
  - The count is a separate `COUNT(*)`, run only when «Count rows» is pressed, as DataGrip does. A
    large table is slow to count, and the page does not need the count.
- **Row numbers.** A pinned column on the left shows each row's place in the filtered, sorted
  result, `offset + i + 1`: page 2 starts at 201.
  - It is not part of the data and is never edited.
  - A new, unsaved row shows `+`.
- **Drawing.** Only the rows on screen are in the DOM (`@tanstack/react-virtual`).
- **Sort.** A header click cycles ascending → descending → none.
- **Unique order.** Without a sort the engine's own order is used. On SQL Server that is
  `ORDER BY (SELECT NULL)`, which `OFFSET … FETCH` requires.
**Edge cases**: while the next page loads, the last one stays on screen, dimmed.

### DBB-002 A connection can be marked read-only, and the mark is kept in Go
**Implementation**: `db_connections.read_only` (`backend/storage/schema.sql`), the
`db_connections read only` migration step · `dbml.Connection.ReadOnly` ·
`dbbrowse.session.writeTx`
**Behaviour**:
- **Who gets the mark.** It is chosen in the connection's form.
  - A new connection starts **without** it: the person sets it on a database worth protecting.
  - **Every connection saved before this browser existed gets it.** The column was added with
    `DEFAULT 1`, because those connections were saved for reading, and that is what they were
    guaranteed.
- **What it refuses.** With the mark on:
  - `db_apply_changes` refuses, `ErrReadOnly`, even as a dry run;
  - the console refuses any script with a write in it, with `refused: "read_only"`, and runs none
    of it.
  - The refusal is in Go (`writeTx`). The renderer only hides what would be refused: no edit
    controls, and a note in the console.

### DBB-003 Two walls between a read and a write
**Implementation**: `sqlsplit.go` (`Classify`, `singleExpression`) · `browser.go` (`readTx`)
**Behaviour**: a page, a count and a console script that only reads must not change the database,
whatever text the person typed into a filter or the console.
1. **The classifier.**
   - **WHERE bar.** Its text is accepted only as one expression: a `;` outside a string or a
     comment refuses it, `ErrNotOneExpression`.
   - **Console.** A script is split at its top-level `;`. The split knows:
     - `'…'`, `"…"`;
     - `--` and nested `/* */` comments;
     - `` `…` `` and `#` comments on MySQL, where `\` also escapes inside a string;
     - `[…]` on SQL Server;
     - `$tag$…$tag$` on PostgreSQL.
   - **Pessimistic.** A statement reads only if:
     - it opens with `SELECT`, `WITH`, `VALUES`, `TABLE`, `SHOW`, `DESCRIBE`, `DESC`, `EXPLAIN` or
       `PRAGMA`;
     - and holds none of `INSERT UPDATE DELETE MERGE INTO TRUNCATE DROP ALTER CREATE GRANT`.
     So a data-modifying CTE writes, and so does `SELECT … INTO` and `SELECT … FOR UPDATE`.
   - **Special cases.** `EXPLAIN ANALYZE` classifies the statement it runs. A `PRAGMA` with `=`
     writes. Anything else writes.
2. **The engine.** Every read runs in a transaction that is always rolled back.
   - PostgreSQL and MySQL open it read-only, so the server refuses a write.
   - SQLite has no read-only transaction. The one link is pinned and set to
     `PRAGMA query_only = ON` for reads, `OFF` for a confirmed write.
   - SQL Server has neither, and ends a statement without a `;`. The rollback is what undoes a
     write there, and the classifier already counts `SELECT 1 DELETE FROM t` as a write.
   - IRIS is read the same way as SQL Server: its ODBC driver is not asked for a read-only
     transaction, and the rollback is the wall.
**Edge cases**:
- `browser_test.go` hands a `DELETE` to the read path directly, past the classifier.
  - SQLite refuses it.
  - `integration_test.go` does the same against real servers. PostgreSQL 17 and MySQL 8.4 refuse
    it; on SQL Server 2022 and IRIS 2026.1 it runs and is rolled back, and the table still has
    every row.

### DBB-004 Only names the schema has
**Implementation**: `browser.go` (`table`, `column`), `dialect.go` (`quote`, `table`)
**Behaviour**: a table, a sort column, a filter column and an edited column must be in the schema
read from the database, or the command fails with `ErrUnknownName`.
- **Quoting.** A name the schema has is quoted per engine, doubling the closing character:
  - `"x"` on PostgreSQL, SQLite and IRIS;
  - `` `x` `` on MySQL;
  - `[x]` on SQL Server.
- **Schema prefix.** SQLite tables are not qualified with their schema (`main`).
- **Values.** No value is ever written into the SQL that runs; values go as parameters (DBB-005).

### DBB-005 Every value is text or null, both ways
**Implementation**: `dialect.go` (`cell`, `param`, `literal`)
**Behaviour**:
- **Reading.** Every cell is a string or null.
  - Bytes that are UTF-8 are text. Any other bytes are `\x` and hex, and their column is not
    editable.
  - Times are ISO 8601:
    - a `DATE` is `2026-12-15`;
    - a `TIME` is `10:30:00`;
    - a timestamp with a zone or offset keeps it.
  - A SQL Server `uniqueidentifier` is put back in its printed byte order.
  - An IRIS boolean is `1` or `0`, not `true` or `false`: a `BIT` there refuses `'true'` on the
    way back (`Field … failed validation`), so the grid shows what an edit can write.
- **Writing.** Each value is a parameter:
  - PostgreSQL: `CAST($n AS <the column's type>)`, because pgx sends text that the server would not
    convert to an integer or a date on its own;
  - SQL Server: `@pN`;
  - MySQL, SQLite and IRIS: `?`.
  - The other four convert from text on their own.
  - Checked for PostgreSQL, MySQL, SQL Server and IRIS in `integration_test.go`: integer, bigint, date,
    timestamp, boolean or bit, decimal and null. Checked for SQLite in `browser_test.go`.
- **Preview.** The statements a save shows are the same ones with the values written in as
  literals, for reading only.

### DBB-006 The console runs everything, asking before it writes
**Implementation**: `console.go` (`Run`) · `SqlConsole.tsx`
**Behaviour**:
- **Running.** ⌘↵ runs the selection, or the whole text.
  - **Reads only:** the script runs at once, in a read transaction (DBB-003).
  - **Writes, not yet confirmed:** nothing runs. The answer has `needs_confirmation` and the
    statements. The renderer lists them and runs the same script again with `confirmed` only if the
    person says so.
  - **Confirmed:** the whole script runs in one transaction. Any failure rolls all of it back.
  - **Read-only connection:** the script is refused (DBB-002).
- **Result.**
  - The last statement that returned rows is shown, up to 1 000 rows; `truncated` says there were
    more.
  - Also shown: the rows affected, the statements run, and the time.
  - A result cannot be edited, but «Copy as» works on it (DBB-012).
- After a confirmed write the schema cache is dropped (DBB-009), since the script may have changed
  a table.

### DBB-007 A row can be edited only if it can be picked out
**Implementation**: `browser.go` (`keyColumns`), `rows.go` (`Browse` marks `editable`) ·
`pendingChanges.ts` · `TableGrid.tsx`
**Behaviour**:
- **Keys.** A row is picked out by the table's primary key, or by its one column that is unique
  and not null.
  - A table with neither is shown read-only, and says why.
  - Binary columns are never editable.
- **Pending edits.** Edits are not written until Save, as in DBeaver:
  - double-click or Enter edits a cell; its menu sets it to NULL;
  - a changed cell is tinted;
  - «Add row» adds a row whose unset columns show `DEFAULT`;
  - «Delete row» strikes a row through;
  - «Discard» drops them all.
  - A row is picked out by its key **as loaded**, so editing the key itself updates the right row.
- Leaving the page with pending edits asks first. That covers another page, a sort, a filter,
  following a key, Back/Forward and Reload.

### DBB-008 A save shows its SQL, then runs in one transaction, row by row
**Implementation**: `apply.go` (`Apply`, `plan`) · `ChangesPreviewModal.tsx`
**Behaviour**:
- **Preview.** Save, or ⌘S, first sends `dryRun`. The answer is the statements, which the person
  reads and confirms.
- **Order.** The save runs deletes, then updates, then inserts, in one transaction.
- **One row each.** Every `UPDATE` and `DELETE` must affect exactly one row.
  - If one affects none (the row is gone) or several, the whole save is rolled back:
    `ErrNotOneRow`, with the statement.
  - A constraint the database enforces, such as a key still referenced, fails the save the same
    way.
**Edge cases**: a key member that is null cannot pick out a row, and is refused.

### DBB-009 Fresh, and nothing kept between starts
**Implementation**: `browser.go` (`schemaFor`, `forget`) · `dbBrowserStore.ts` · `DbExplorer.tsx`
**Behaviour**:
- **Explorer.** Expanding a connection reads its schema from the database the first time in a
  session, and ↻ reads it again.
- **Rows.** Rows are read on every page, and Reload (F5) reads them again.
- **Name checks.** Go keeps the schema it checks names against (DBB-004) for at most two minutes,
  so a page turn does not re-read the catalogue. Reload, ↻ and a confirmed console write drop it.
- **Nothing persisted.** Neither the schemas nor the open tabs survive a restart.
- **Dependencies, as of 2026-12-15.** The four drivers were on their latest releases:
  - pgx v5.13.0;
  - go-sql-driver/mysql v1.11.0;
  - go-mssqldb v1.12.0;
  - modernc.org/sqlite v1.64.0.

  IRIS came after, through `github.com/slingdata-io/godbc` v0.0.11 and InterSystems' ODBC kit
  2026.2.0.221.0 (`15-dbml.md` DBML-030).

  `@dbml/core` went from 13.1.0 to 13.1.1.

### DBB-010 A foreign key is a link
**Implementation**: `fkNav.ts` (`outgoingRefs`, `follow`), `history.ts` · `ResultTable.tsx` ·
`dbBrowserStore.ts` (`navigate`, `goBack`, `goForward`)
**Behaviour**:
- **Where links come from.** The keys come from the `refs` of the schema the explorer read.
  - The header of a key column carries a link mark.
  - Each of its cells with a value carries a link icon.
- **Following.** The icon, ⌘+click on the cell, or «Open the referenced row» in its menu opens the
  referenced table in the same tab.
  - It is filtered by `to_column = value`, all members for a composite key.
  - The filters are structured (`filters`), passed as parameters, and shown as chips that can be
    removed.
- **Null.** A null key, or one with a null member, references nothing and is not a link.
- **History.** Each tab keeps a history, like a browser:
  - following a key adds a step;
  - a filter or a sort changes the current step;
  - Back and Forward (⌘[ ⌘]) walk it;
  - a new step after going back drops what lay ahead.

### DBB-011 The rows that point at this one
**Implementation**: `fkNav.ts` (`incomingRefs`, `referencing`) · `TableGrid.tsx` (the row menu)
**Behaviour**:
- **The menu.** A row's menu lists every key elsewhere that references this table: «Rows of
  `schema.table` that reference this one (columns)».
- **What it opens.** Choosing one opens that table filtered by its key columns equal to this row's
  referenced values. It is DBeaver's "references" panel, as a step in the tab's history.

### DBB-012 Copy as
**Implementation**: `copyAs.ts` · `TableGrid.tsx`, `SqlConsole.tsx`
**Behaviour**:
- **What is copied.** The selected rows, picked on the row numbers with ⇧/⌘ for ranges and
  additions, or else the row the menu was opened on.
- **Formats.**
  - **TSV**, with a header, which is ⌘C. Null is empty, and tabs and line breaks become spaces.
  - **CSV** per RFC 4180.
  - **JSON**: an array of objects, values as text, null kept.
  - **SQL INSERT**: one statement per row in the engine's quoting, values as literals.
- ⌘C on one selected cell copies its value alone.
- The text goes through `copyText`, because WKWebView refuses the clipboard without a live gesture.

### DBB-013 A tree, tabs, and a dialog for the connection
**Implementation**: `DbConnectionsView.tsx` (`BrowserTabs`) · `ConnectionModal.tsx` · `DbExplorer.tsx`
**Behaviour**: the layout of DataGrip and DBeaver.
- **Left: the tree** of the active workspace's connections (`15-dbml.md` DBML-023): connection →
  schema → table.
  - **Schemas start folded**, and each opens on its own. A server's catalogue is opened one schema
    at a time; IRIS alone lists dozens.
  - A connection with one schema shows its tables with no schema level.
- **Right: the tabs.** A table and a SQL console each open in a tab of their own; opening a console
  twice gives two tabs.
  - **Nothing open:** an empty panel says to pick a table or open a console from the tree.
  - **No connection saved:** the whole module is an empty state whose button creates one.
  - **Another workspace's tabs** stay open, hidden, and come back with it.
- **The connection in a dialog.** «New connection» and the pencil open `ConnectionModal` over the
  browser; it never takes the tabs' place.
  - **Save** stores it and closes.
  - **Test** saves first (the password is looked up by id), tests, and stays open on the saved
    connection.
  - **Delete** asks first, and closes the connection's tabs.
  - **Workspace** moves a saved connection to another workspace (DBML-023).
- **Why it changed in 4.4.** The form used to take the right side, opened by itself when nothing
  was saved and stayed open after a save. A console opened from the tree while it showed was
  created but hidden behind it, so «Open a SQL console» looked as if it did nothing.

---

## Test coverage

- `backend/dbbrowse/sqlsplit_test.go`:
  - splitting: strings, comments, dollar quotes, MySQL escapes and `#`, SQL Server brackets;
  - classifying: `WITH … DELETE`, `SELECT INTO`, `EXPLAIN ANALYZE`, `PRAGMA x = 1`,
    `FOR UPDATE`;
  - the one-expression check;
  - quoting, parameters and paging per engine, IRIS included, and IRIS's `1`/`0` booleans;
  - the text of every kind of value.
- `backend/dbbrowse/browser_test.go`, on a SQLite file:
  - paging and `has_more`;
  - what is editable;
  - filters, null filters and the count;
  - unknown names;
  - a smuggled write refused by `query_only`;
  - the preview, the save, and the rollback when a row is gone;
  - the refusals;
  - the console's reads, confirmation, rollback and read-only refusal.
- `backend/dbbrowse/integration_test.go`, behind `CORAFLOW_DB_IT=1`, against real servers:
  - **What it covers:**
    - the casts from text;
    - a save, and a refused delete of a referenced row;
    - the engine's wall: PostgreSQL and MySQL refuse a write on the read path, and SQL Server and
      IRIS roll it back;
    - the console.
  - **Last run:** 2026-12-15, in Docker, against:
    - PostgreSQL 17: `docker run -e POSTGRES_PASSWORD=… -e POSTGRES_DB=shop -p 55432:5432 postgres:17`;
    - MySQL 8.4: `docker run -e MYSQL_ROOT_PASSWORD=… -e MYSQL_DATABASE=shop -p 53306:3306 mysql:8.4`;
    - SQL Server 2022: `mcr.microsoft.com/mssql/server:2022-latest`, with `ACCEPT_EULA=Y`, accepted
      by the operator that day, and `CREATE DATABASE shop` through `sqlcmd`.
    - InterSystems IRIS 2026.1.0, on 2026-12-15, in OrbStack:
      `docker run -d -p 51972:1972 containers.intersystems.com/intersystems/iris-community:latest-em
      --check-caps false` (the Community licence accepted by the operator that day), then
      `_SYSTEM`'s password set with `ChangePassword` off through `iris session IRIS -U %SYS`. The
      run fetched the real ODBC kit and checked its digest.
  - **What it found:** the SQL Server keys defect recorded in `15-dbml.md` DBML-026.
  - **Environment variables:**
    - `CORAFLOW_DB_IT_PASSWORD`, `CORAFLOW_DB_IT_PG_PORT`, `CORAFLOW_DB_IT_MYSQL_PORT`;
    - `CORAFLOW_DB_IT_MSSQL_PORT` and `CORAFLOW_DB_IT_MSSQL_PASSWORD`, since SQL Server demands a
      complex password;
    - `CORAFLOW_DB_IT_IRIS_PORT` and `CORAFLOW_DB_IT_IRIS_PASSWORD`; the user is `_SYSTEM` and the
      namespace `USER`, and the kit is kept between runs under the temporary directory.
- `backend/storage/storage_test.go`: an existing connection becomes read-only when the column
  arrives.
- `backend/dbml/store_test.go`: the read-only mark round-trips.
- `frontend/src/lib/dbbrowse/*.test.ts`: history, following keys both ways, pending edits, copy
  formats, error text.
- `frontend/src/components/dbconn/TableGrid.test.tsx`:
  - row numbers across pages;
  - following a key by its icon and by ⌘+click, and Back;
  - an edit kept pending, previewed and saved;
  - no edit controls on a read-only connection;
  - the note on a keyless table.
- `frontend/src/components/dbconn/DbConnectionsView.test.tsx`:
  - the empty panel, and a new connection created in a dialog that closes on save;
  - a console opened right after a save shows its tab (the 4.3 defect, DBB-013);
  - schemas start folded and open one at a time;
  - Test saves first and keeps the dialog open; Delete asks; moving to another workspace;
  - the active workspace's list, and another's tabs hidden, not closed, after a switch;
  - the tree reads a schema and opens a table in a tab;
  - IRIS is offered on port 1972, by namespace, with TLS off and disabled;
  - the read-only mark survives an edit.
