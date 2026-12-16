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
  - `browser.go` — the kept handle, the schema cache, the two transactions (DBB-016).
- `backend/dbml/browsing.go` — what `dbbrowse` borrows from the importer: opening a connection,
  reading its schema, the error scrub.
- `backend/dbml/schemas.go` — the schemas a connection reads, and listing them (DBB-015).
- `backend/dbbrowse/sourcetable.go` — which table a console result was read from (DBB-006).
- `backend/dbml/store.go`, `backend/storage/migrations.go` — the read-only mark (DBB-002).
- `frontend/src/components/dbconn/`:
  - `DbConnectionsView.tsx` — the tree, the tabs and the empty panel (DBB-013);
  - `ConnectionModal.tsx` — the connection dialog;
  - `DbExplorer.tsx`;
  - `TableGrid.tsx` — a table: `TableGrid` is a tab, `TableBrowser` the same table with its history
    given by whoever shows it (a tab, or a console's result panel);
  - `EditableRows.tsx` — rows edited and followed: a table's page, or a console result read from one
    table (DBB-006, DBB-007, DBB-010, DBB-011, DBB-012);
  - `ResultTable.tsx`;
  - `SqlConsole.tsx` — the console (DBB-006, DBB-013);
  - `sqlCompletion.ts` — the console's completion, Monaco's side (DBB-014);
  - `connectionActions.ts` — moving, deleting and picking schemas, shared by the dialog and the
    tree's menu;
  - `SchemaPicker.tsx`, `SchemaPickerModal.tsx`, `schemaPick.ts` — choosing the schemas
    (DBB-015);
  - `ChangesPreviewModal.tsx`.
- `frontend/src/lib/dbbrowse/`:
  - `fkNav.ts`, `history.ts` — following keys;
  - `pendingChanges.ts` — unsaved edits;
  - `copyAs.ts`;
  - `failureText.ts`;
  - `sqlLex.ts` — the console's statements, with `sqlsplit.go`'s lexical rules;
  - `sqlComplete.ts`, `sqlKeywords.ts` — what completion offers (DBB-014).
- `frontend/src/state/dbBrowserStore.ts` — the open tabs, the schemas read and the saved consoles.

## Commands

| Command | Caller parameters | Returns |
|---|---|---|
| `db_browse_rows` | `connectionId`, `request: DbBrowseRequest`, `refreshSchema: bool` | `DbPage` — DBB-001 |
| `db_count_rows` | `connectionId`, `request: DbBrowseRequest` | `number` — DBB-001 |
| `db_apply_changes` | `connectionId`, `table: DbTableRef`, `changes: DbChanges`, `dryRun: bool` | `DbApplyResult` — DBB-008 |
| `db_run_sql` | `connectionId`, `sql`, `confirmed: bool` | `DbConsoleResult` — DBB-006 |
| `db_read_schema` | `connectionId`, `refresh: bool` | `DbmlSchemaSnapshot` — DBB-009 |
| `db_list_schemas` | `connectionId` | `DbSchemaInfo[]` — DBB-015 |

- Every error goes through `dbml.CommandError`:
  - a connection that cannot be reached is `DB_CONNECTION_REFUSED: ` followed by the driver's
    words, scrubbed of the password (DBML-024);
  - anything else is the plain message.
- A server's connection stays open between commands, and closes after five minutes unused
  (DBB-016). SQLite is opened and closed by each command, with the importer's settings (one link,
  none idle), so its file is never left open.
- 30 s per query.

---

## Rules

### DBB-001 A page at a time, numbered by its place in the table
**Implementation**: `backend/dbbrowse/rows.go` (`Browse`, `Count`), `dialect.go` (`page`) ·
`TableGrid.tsx` · `ResultTable.tsx`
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
- **How each engine cuts a page.**
  - PostgreSQL, MySQL and SQLite: `LIMIT … OFFSET`.
  - SQL Server: `OFFSET … ROWS FETCH NEXT … ROWS ONLY`.
  - IRIS: `SELECT TOP offset+limit`, and the rows before the page are dropped as they are read.
    - **Why it changed on 2026-12-16.** IRIS hands a foreign table's `LIMIT` to the server behind
      it. Against SQL Server that fails: «Gateway Exception … Incorrect syntax near 'LIMIT'»,
      measured on IRIS 2026.2 with tables of a `CREATE FOREIGN SERVER` to SQL Server. `TOP` works
      there, with `WHERE` and `ORDER BY`. It also opens an IRIS before 2025.1, which has no `LIMIT`.
    - The cost: page *n* reads the *n − 1* pages before it, and drops them.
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

### DBB-006 The console runs a statement or the script, asking before it writes
**Implementation**: `console.go` (`Run`) · `SqlConsole.tsx` · `sqlLex.ts`
**Behaviour**:
- **Running.** As in DataGrip:
  - **⌘↵** runs the selection, or else the statement the caret is in. A statement ends at a `;`
    outside strings and comments, read with the same rules as `sqlsplit.go`. A caret on a blank line
    after a `;` runs the statement before it. The editor shades that statement.
  - **⇧⌘↵** runs the whole text. Before 4.5 this was what ⌘↵ did.

  Then, for what runs:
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
  - «Copy as» works on any result (DBB-012).
- **Editing a result** (since 2026-12-16), as in DataGrip and DBeaver. A result is a table's rows
  when the script is **one** statement of this shape, recognised by `sourcetable.go`:

  `SELECT [TOP n] * | t.* | col, t.col, … FROM [schema.]table [[AS] alias] [WHERE … | ORDER BY … | LIMIT … | OFFSET … | FETCH …]`

  - Then `source` names the table and `key_columns` its key. The result is edited as a page of the
    table is: pending edits, Save with its SQL first, one transaction, through `db_apply_changes`
    (DBB-007, DBB-008). After a save the same query runs again.
  - **The table** is found in the schema read: with its schema when written, else the one table of
    that name, else the one in the engine's default schema (`public`, `dbo`, `SQLUser`). A bare
    name compares in any case; a quoted one exactly.
  - **The schema** is read only for such a script, before the link is pinned, and usually comes
    from the cache the tree filled (DBB-009). If it cannot be read, the query still runs, read-only.
  - **Why so narrow.** A join, a second table after a comma, a subquery in `FROM`, `UNION`,
    `GROUP BY`, `HAVING`, `DISTINCT`, a column alias, an expression or a function would make a
    result column stand for something other than the table's own column, and an edit of it would
    write the wrong place. Any of them leaves the result read-only: not recognising a query is
    safe, recognising a wrong one is not.
  - **When it cannot be edited**, `read_only_reason` says why, and the panel shows it:
    - `query`: not that shape, or a table the schema does not have;
    - `read_only`: the connection is read-only;
    - `no_key`: the table has nothing that picks out a row;
    - `key_missing`: the result leaves out a key column, or shows a column twice.

    With `source` set, its keys can still be followed (DBB-010).
  - Pending edits are asked about before anything replaces them: another run, or following a key.
- **Output.** Every run adds a line to the Output pane: the time, the statement on one line, and
  what came back (statements, rows, rows affected, ms) or the error, in red. A failure or a run
  with no rows shows Output; one with rows shows Result. An error no longer covers the last result.
- After a confirmed write the schema cache is dropped (DBB-009), and the renderer reads the schema
  again, so the tree and completion see a table the script created or changed.

### DBB-007 A row can be edited only if it can be picked out
**Implementation**: `browser.go` (`keyColumns`), `rows.go` (`Browse` marks `editable`),
`console.go` (`editBlock`), `apply.go` · `pendingChanges.ts` · `editBlock.ts` · `TableGrid.tsx`
**Behaviour**:
- **Keys.** A row is picked out by the table's primary key, or by its one column that is unique
  and not null.
  - A table with neither is shown read-only, and says why.
  - Binary columns are never editable.
- **Why not.** A page says why none of its rows can be edited (`read_only_reason`), as a console
  result does: `read_only` (the connection's mark, DBB-002), `foreign_table`, or `no_key`; null when
  they can be. The grid shows that line over the rows.
- **An IRIS foreign table is never edited**, though it has a key. IRIS reads it but does not
  compile an `UPDATE` or a `DELETE` of it (`<UNDEFINED> %ptrel`, measured on 2026.2 by preparing
  each, not running it), and its documentation says nothing of writes.
  - The line names the remote table and its server (`dbo.orders` on `SQLUSER.MSSQL`): the rows are
    edited through a connection to that server.
  - `db_apply_changes` refuses one (`ErrForeignTable`), even for the preview.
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

### DBB-009 Fresh schemas, and the consoles' text kept
**Implementation**: `browser.go` (`schemaFor`, `forget`, `ReadSchema`) · `dbBrowserStore.ts` ·
`DbExplorer.tsx` · `store.go` (`DeleteConnection`)
**Behaviour**:
- **Explorer.** Expanding a connection reads its schema the first time in a session, through
  `db_read_schema`; ↻ reads it again from the database. Only the schemas the connection picked are
  read (DBB-015).
- **Rows.** Rows are read on every page, and Reload (F5) reads them again.
- **One schema, kept.** The explorer's schema and the one Go checks names against (DBB-004) are
  the same read, kept in Go with the connection's handle (DBB-016): the first table opened after
  the tree does not read the catalogue again, and neither does any page after.
  - It is kept until ↻, Reload, a confirmed console write, or a save of the connection drops it.
  - **Why it changed on 2026-12-16.** Until then the tree read the schema through the importer's
    `dbml_introspect_database`, and the browser read it again for its name checks, for two minutes
    at a time; with IRIS's dozens of schemas that was most of the wait for the first page.
- **Consoles.** Opening a console reads its connection's schema if the session has not, for
  completion (DBB-014).
- **What survives a restart.** The consoles' text, and nothing else: not the schemas, not the
  table tabs, not the results.
  - **Where.** `app_settings`, key `db-consoles:{connectionId}`, a JSON list with one text per
    open console (`03-storage.md`).
  - **Written** 400 ms after the last keystroke, and when a console opens or closes. Only a
    connection whose saved consoles were read this session is written, so a failed read never
    overwrites what was saved.
  - **Read** when a workspace's list of connections loads, once per connection per session; each
    text comes back as a console tab.
  - **Deleted** by Go with the connection, in the same transaction.
  - **Why it changed in 4.5.** Until then nothing was kept, and closing CoraFlow lost every query
    typed; DataGrip keeps its consoles.
- **Dependencies, as of 2026-12-15.** The four drivers were on their latest releases:
  - pgx v5.13.0;
  - go-sql-driver/mysql v1.11.0;
  - go-mssqldb v1.12.0;
  - modernc.org/sqlite v1.64.0.

  IRIS came after, through `github.com/slingdata-io/godbc` v0.0.11 and InterSystems' ODBC kit
  2026.2.0.221.0 (`15-dbml.md` DBML-030).

  `@dbml/core` went from 13.1.0 to 13.1.1.

### DBB-015 A connection reads only the schemas it picked
**Implementation**: `dbml/schemas.go` (`schemaFilter`, `ListSchemasOpen`) · `engines.go`,
`engines_iris.go` · `store.go` · `SchemaPicker.tsx`, `SchemaPickerModal.tsx`, `schemaPick.ts` ·
`DbExplorer.tsx` · `ConnectionModal.tsx`
**Behaviour**: DataGrip's "Schemas" tab: a server such as IRIS holds dozens of schemas nobody opens
(`Ens*`, `EnsLib_*`, …), and reading them all is what made a connection slow.
- **Which engines.** PostgreSQL, SQL Server and IRIS. MySQL reads the database it names and SQLite
  has no schemas, so they offer no pick and a pick saved on them is ignored.
- **Kept on the connection.** `db_connections.schemas`, a JSON list (`03-storage.md`); `[]` reads
  every schema, which is what every connection does until the person picks.
  - `dbml_save_connection` takes `schemas`; **null or absent keeps what is stored**, as a blank
    password does, so the dialog's save never forgets a pick it did not open. Blanks and repeats
    are dropped.
- **What is read.** Every catalogue query gets `schema IN (…)`, with the names as parameters:
  columns, keys and indexes. A foreign key is kept only when both ends are in picked schemas: one
  towards a table that was not read would point at nothing. PostgreSQL's enums are read from every
  schema, since a picked table may use a type declared elsewhere.
- **The same pick for the schema designer.** Its import from a database reads the same schemas
  (`15-dbml.md` DBML-023).
- **Listing them.** `db_list_schemas` answers each schema that holds a base table, with how many,
  from `INFORMATION_SCHEMA.TABLES`. On IRIS the name goes through `%EXACT`: grouping by its default
  collation upper-cases it (`cfpick_a` came back `CFPICK_A`, measured on IRIS Community 2026.1.0).
- **Choosing.** Three ways in:
  - a line under an expanded connection, «Schemas: all» or «Schemas: 3 chosen», opens the picker;
  - the connection's menu, «Choose schemas…»;
  - in the connection's dialog, for a saved connection, «Choose schemas…» lists them inside it.
  - The picker shows each schema with its tables, a filter, All and None, and how many of how many
    are read. A picked schema that is no longer listed stays shown, to be unchecked.
  - Every schema checked saves `[]`, so schemas created later are read too. Nothing checked cannot
    be saved.
  - After a save the tree reads the schema again with the new pick.

### DBB-016 A server's connection stays open while it is used
**Implementation**: `browser.go` (`open`, `attach`, `release`, `entryLocked`) · `dbml/introspect.go`
(`browsingPool`) · `dbml/browsing.go`
**Behaviour**: as DataGrip keeps a data source connected.
- **Kept.** The first command on a server connection dials it; the next ones reuse the handle: at
  most two links, one kept idle for five minutes, none older than thirty. The password is read from
  the credential store only to dial.
- **Started over** when the connection is saved — a new address, password or pick of schemas: the
  saved row's `updated_at` changes, the old handle is closed and its schema dropped. A deleted
  connection's handle is closed by the next command that names it.
- **A link that died.** The ODBC driver only notices a dropped link when a statement fails, so:
  - a handle unused for 30 s is pinged before it is used, and dialled again if it does not answer;
  - a kept handle that fails while a command opens is thrown away and dialled again, once;
  - after any failed command, the link it used is pinged, and a handle that does not answer is
    thrown away, so the next command dials instead of failing the same way.
- **SQLite** is opened and closed by every command (DBML-026): an open file would stay locked.
- **The walls are unchanged** (DBB-003): every read still runs in its own transaction on its pinned
  link, rolled back at the end.
- **Accepted cost.** An IRIS connection kept open holds a licence slot for up to five minutes.
- **Measured** on 2026-12-16, IRIS Community 2026.1.0 in OrbStack with 1 516 tables, through a proxy
  holding each packet 15 ms each way:

  | | Before | After |
  |---|---|---|
  | Tree, every schema | 1 240 ms | 909 ms |
  | Tree, one schema picked | — | 422 ms |
  | First table opened | 969 ms | 97 ms |
  | Next page | 212 ms | 81 ms |

### DBB-010 A foreign key is a link
**Implementation**: `fkNav.ts` (`outgoingRefs`, `follow`), `history.ts` · `EditableRows.tsx` ·
`ResultTable.tsx` · `dbBrowserStore.ts` (`navigate`, `goBack`, `goForward`, `openTable`) ·
`SqlConsole.tsx` (the result's history)
**Behaviour**:
- **Where links come from.** The keys come from the `refs` of the schema the explorer read.
  - The header of a key column carries a link mark.
  - Each of its cells with a value carries a link icon.
- **Following.** The icon, ⌘+click on the cell, or «Open the referenced row» in its menu opens the
  referenced table in place: in the same tab, or in a console's result panel.
  - «… in a new tab», in the menu, opens it in a tab of its own instead — what DBeaver's ⌘+click on
    the icon does.
  - It is filtered by `to_column = value`, all members for a composite key.
  - The filters are structured (`filters`), passed as parameters, and shown as chips that can be
    removed.
- **Null.** A null key, or one with a null member, references nothing and is not a link.
- **History.** Each tab keeps a history, like a browser:
  - following a key adds a step;
  - a filter or a sort changes the current step;
  - Back and Forward (⌘[ ⌘]) walk it;
  - a new step after going back drops what lay ahead.
- **In a console** (since 2026-12-16), as DBeaver does with a result: a key in a result read from
  one table (DBB-006) leads to the referenced table **in the result panel**, paged, filtered and
  editable as a tab is.
  - The panel's history starts at the query's result; each followed key adds a step.
  - Back from the first table shows the same result again, as it was read: the query does not run
    again. Forward goes back to the table.
  - Another run starts the history over.
- **A foreign table on IRIS** (a `CREATE FOREIGN TABLE` to another server) links like any other
  table since 2026-12-16. IRIS declares no constraint for it, so its key and its references are
  read from the server behind it (`15-dbml.md` DBML-030). A reference is a link when both ends are
  foreign tables of the schemas read.

### DBB-011 The rows that point at this one
**Implementation**: `fkNav.ts` (`incomingRefs`, `referencing`) · `EditableRows.tsx` (the row menu)
**Behaviour**:
- **The menu.** A row's menu lists every key elsewhere that references this table: «Rows of
  `schema.table` that reference this one (columns)».
- **What it opens.** Choosing one opens that table filtered by its key columns equal to this row's
  referenced values. It is DBeaver's "references" panel, as a step in the tab's history — or, from a
  console's result, in the panel's.

### DBB-012 Copy as
**Implementation**: `copyAs.ts` · `EditableRows.tsx`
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
- **The connection in a dialog.** «New connection» and «Edit connection…» open `ConnectionModal`
  over the browser; it never takes the tabs' place.
  - **Save** stores it and closes.
  - **Test** saves first (the password is looked up by id), tests, and stays open on the saved
    connection.
  - **Delete** asks first, and closes the connection's tabs.
  - **Workspace** moves a saved connection to another workspace (DBML-023).
- **Why it changed in 4.4.** The form used to take the right side, opened by itself when nothing
  was saved and stayed open after a save. A console opened from the tree while it showed was
  created but hidden behind it, so «Open a SQL console» looked as if it did nothing.
- **Menus** (4.5). A right-click on a connection, or its «…» button for the keyboard, offers: open a
  console, read the schema again, choose its schemas (DBB-015), edit, «Move to X» for each other workspace, and delete (asking
  first). A move is the dialog's save with the other workspace and the password left blank.
  A right-click on a table offers: open it, a new console with `SELECT * FROM schema.table;`, and
  copying its qualified name or that `SELECT`, both quoted as the engine needs.
- **Filter** (4.5). A field above the tree keeps only the tables whose name holds what is typed
  (case ignored), in every expanded connection, with their schemas unfolded.
- **The console** (4.5), laid out as DataGrip's query console:
  - a toolbar with Run (⌘↵) and Run all (⇧⌘↵), how far the schema for completion was read, the
    read-only lock, and the engine and target;
  - the editor fills the room, with line numbers and the current statement shaded;
  - below it, a results panel resized by its top edge (one height for every console, kept for the
    session), with two tabs: Result (the grid) and Output (DBB-006);
  - a connection's consoles are numbered: «Console · QA», «Console 2 · QA».

### DBB-014 Completion from the schema, in the renderer
**Implementation**: `sqlComplete.ts` · `sqlKeywords.ts` · `sqlCompletion.ts` · `sqlLex.ts`
**Behaviour**: as DataGrip and DBeaver complete, without a trip to Go or the database per keystroke.
- **Source.** The schema the tree reads (DBB-009). It is indexed once per read: tables by name and
  by `schema.name`, tables by schema, all lower case. A new read gives a new index.
- **What is offered**, by the words before the caret in the current statement only:
  - after `FROM`, `JOIN`, `UPDATE`, `INTO`, `TABLE` and the like, or a comma in a `FROM`: tables and
    schemas. A table is written `schema.table` unless the connection has one schema or the schema
    is the engine's default (`public`, `dbo`, `SQLUser`, `main`);
  - after `schema.`: that schema's tables;
  - after `alias.` or `table.`: that table's columns, with their type and `PK`. Aliases come from the
    statement's `FROM`/`JOIN`, also the ones written after the caret;
  - after `SELECT`, `WHERE`, `ON`, `AND`, `SET`, `BY`, a comma or an operator: the columns of the
    statement's tables, then functions;
  - keywords last, everywhere; the engine's own (`TOP` on IRIS and SQL Server, `LIMIT` elsewhere).
  - nothing inside a string or a comment.
- **Names** are quoted as the engine needs (`"x"`, `` `x` ``, `[x]`) when they are reserved or not
  plain identifiers; IRIS's leading `%` counts as plain.
- **At most 200** suggestions per request, filtered by the typed prefix; past that the list is
  marked incomplete and Monaco asks again as the prefix grows.
- **Measured** (`sqlComplete.test.ts`, 5 000 tables × 40 columns, on the development Mac): the index
  in 2.5 ms, a request in 0.044 ms at the median and 1.5 ms at the 95th percentile. The test fails
  above 500 ms to index or 20 ms at the 95th percentile.
- **A heuristic.** It reads tokens, not a parse tree: when it cannot tell, it offers keywords rather
  than invent columns.

---

## Test coverage

- `backend/dbbrowse/sqlsplit_test.go`:
  - splitting: strings, comments, dollar quotes, MySQL escapes and `#`, SQL Server brackets;
  - classifying: `WITH … DELETE`, `SELECT INTO`, `EXPLAIN ANALYZE`, `PRAGMA x = 1`,
    `FOR UPDATE`;
  - the one-expression check;
  - quoting, parameters and paging per engine, IRIS's `TOP` and the rows it skips included, and
    IRIS's `1`/`0` booleans;
  - the text of every kind of value.
- `backend/dbbrowse/browser_test.go`, on a SQLite file:
  - paging and `has_more`;
  - what is editable;
  - filters, null filters and the count;
  - unknown names;
  - a smuggled write refused by `query_only`;
  - the preview, the save, and the rollback when a row is gone;
  - the refusals;
  - the console's reads, confirmation, rollback and read-only refusal;
  - a console result of one table: its source, key and editable columns, saved through the table,
    and each reason a result stays read-only;
  - the rows a page skips (`collect`);
  - an IRIS foreign table (marked in the cached schema): read, its key kept, never editable, its
    save refused, and its console result read-only with the reason.
- `frontend/src/lib/dbbrowse/editBlock.test.ts` and the grid and console tests: the line each
  reason shows, a foreign table's naming its server, and its keys still followed.
- `backend/dbbrowse/sourcetable_test.go`: the shapes of SELECT recognised per engine and with
  quotes, the ones refused, and how the table is found.
- `backend/dbbrowse/integration_test.go`, behind `CORAFLOW_DB_IT=1`, against real servers:
  - **What it covers:**
    - the casts from text;
    - a save, and a refused delete of a referenced row;
    - the engine's wall: PostgreSQL and MySQL refuse a write on the read path, and SQL Server and
      IRIS roll it back;
    - the console, and its result of one table named without a schema;
    - walking every page, which IRIS cuts with `TOP`.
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
- `backend/dbbrowse/keep_test.go` (DBB-016): one dial for many commands and one password read;
  SQLite dialled every time and closed; the schema kept past two minutes until ↻; a save dials
  again; a dead handle dialled again, idle or not; a failed statement keeps the handle; a deleted
  connection's handle closed; the explorer's schema is the browser's.
- `backend/dbml/schemas_internal_test.go`: the schema condition per engine, and none for MySQL.
- `backend/dbbrowse/integration_test.go` `TestSchemaPickAgainstRealServers` (DBB-015): the listing
  with its counts, a pick that reads one schema and drops the key towards the other, and both.
  Run on 2026-12-16 against PostgreSQL 17 and IRIS Community 2026.1.0; SQL Server was not run.
- `backend/dbml/store_test.go`: the read-only mark round-trips; the pick of schemas round-trips,
  is kept by a save that does not name it, and empties back to every schema; deleting a
  connection deletes its saved consoles, and only its.
- `backend/storage/storage_test.go`: an existing connection reads every schema when the column
  arrives.
- `frontend/src/lib/dbbrowse/*.test.ts`: history, following keys both ways, pending edits, copy
  formats, error text; the console's statements per engine (`sqlLex.test.ts`); completion's
  contexts, aliases, quoting, cap and speed (`sqlComplete.test.ts`).
- `frontend/src/state/dbBrowserStore.test.ts`: consoles numbered per connection, restored once,
  saved after the pause and on close, never written over after a failed read, forgotten with their
  connection.
- `frontend/src/components/dbconn/TableGrid.test.tsx`:
  - row numbers across pages;
  - following a key by its icon and by ⌘+click, and Back;
  - an edit kept pending, previewed and saved;
  - no edit controls on a read-only connection;
  - the note on a keyless table.
- `frontend/src/components/dbconn/SqlConsole.test.tsx` (DBB-006, DBB-010):
  - a result of one table edited, previewed, saved through the table and read again without asking;
  - a new run asks before dropping pending edits;
  - ⌘+click follows a key in the panel, Back shows the result without running it again, Forward
    returns;
  - «… in a new tab» opens the key's row in a tab of its own;
  - a result that is not one table's says why, with no edit and no link; one without its key still
    links.
- `frontend/src/components/dbconn/DbConnectionsView.test.tsx`:
  - the empty panel, and a new connection created in a dialog that closes on save;
  - a console opened right after a save shows its tab (the 4.3 defect, DBB-013);
  - schemas start folded and open one at a time;
  - Test saves first and keeps the dialog open; Delete asks; moving to another workspace;
  - the active workspace's list, and another's tabs hidden, not closed, after a switch;
  - the tree reads a schema and opens a table in a tab;
  - IRIS is offered on port 1972, by namespace, with TLS off and disabled;
  - the read-only mark survives an edit;
  - the tree's menus: moving, deleting, a new console with a `SELECT`; the filter;
  - saved consoles come back, the second numbered; a failed run lands in Output; the console reads
    the schema for completion;
  - choosing schemas from the tree: listed with their tables, saved, read again; nothing checked
    cannot be saved; a listing that failed says why; ↻ reads the database again; from the dialog, a
    save that never opened the list keeps the pick, and one made there is saved.
- `frontend/src/components/dbconn/schemaPick.test.ts`: `[]` as every schema, toggling, a picked
  schema no longer listed, the engines that offer a pick.
