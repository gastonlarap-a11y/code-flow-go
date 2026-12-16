# 15 — Schema designer

## Scope

- `src/CodeFlow.App/Dbml/` — `DbmlCommands.cs`, `DbmlDocuments.cs`, `DbmlLayoutStore.cs`,
  `DbmlAssistant.cs`, `DbmlTablePosition.cs`, `DbmlJsonContext.cs`, `DbmlConnection.cs`,
  `DbmlConnectionStore.cs`, `DbmlSnapshot.cs`, `DbmlSnapshotBuilder.cs`, `IDbmlIntrospector.cs`,
  `DbmlIntrospection.cs`
- `src/CodeFlow.App/Dbml/Introspectors/` — `Catalogue.cs`, `PostgresIntrospector.cs`,
  `SqlServerIntrospector.cs`, `MySqlIntrospector.cs`, `SqliteIntrospector.cs`
- `src/CodeFlow.App/Ai/Prompts/` — `DBML_EDIT_PROMPT.txt`, `DBML_REVIEW_PROMPT.txt`,
  `DBML_EXPLAIN_PROMPT.txt`
- `frontend/src/lib/dbml/` — `parse.ts` (the `@dbml/core` boundary), `model.ts`, `identifiers.ts`,
  `editDbml.ts`, `cardEdit.ts`, `layout.ts`, `edges.ts`, `routing.ts`, `inflect.ts`,
  `relationPhrase.ts`, `viewport.ts`, `documentPath.ts`, `assist.ts`, `emitDbml.ts`,
  `connectionError.ts`, `drivers.ts`
- `frontend/src/lib/dbml/exporters/` — `sql.ts`, `prisma.ts`
- `frontend/src/lib/dbml/importers/` — `sql.ts`, `prisma.ts`
- `frontend/src/state/dbmlStore.ts`
- `frontend/src/components/dbml/` — `DbmlView.tsx`, `DbmlCanvas.tsx`, `DbmlViewportControls.tsx`,
  `NewDbmlModal.tsx`, `ExportDbmlModal.tsx`, `ImportDbmlModal.tsx`, `DbmlAiModal.tsx`,
  `DbConnectionPicker.tsx`
- `frontend/src/components/dbconn/DbConnectionsView.tsx` — Tools → DB connections (`DBML-023`);
  `ConnectionModal.tsx` and `connectionDraft.ts` — creating, editing and moving one
- `backend/dbml/engines_iris.go`, `backend/irisodbc/` — InterSystems IRIS, written here rather than
  ported (`DBML-030`)
- `frontend/src/components/editor/DbmlPreview.tsx` — the Editor's quick look, drawn by the same
  canvas

A workbench for [DBML](https://dbml.dbdiagram.io) documents: the `.dbml` files of the open folder,
an editor, and the entity diagram the text produces, updated as it is typed.

**The split of responsibility is the shape of this feature.** A schema document is a file in the
user's folder, so opening, saving and creating one are `read_file_text`, `write_file_text` and
`create_file` — commands that already exist and that need no repository. Parsing, layout and
rendering all live in the renderer, where `@dbml/core` is. What the sidecar owns is the one thing
the renderer cannot do: walking a folder for documents.

`frontend/src/components/editor/DbmlPreview.tsx` (the `.dbml` preview inside the Editor module)
stays as the quick look at a document you already have open in the file tree, and **draws with this
module's canvas** — see `DBML-018`.

## Commands

Contract (parameters, return types) is `01-ipc-surface.md`'s `src/CodeFlow.App/Dbml/DbmlCommands.cs`
table. One line each:

- `dbml_list_documents` — every `.dbml` file under a folder, project-relative and sorted.
- `dbml_load_layout` — the positions a person gave one document's tables.
- `dbml_save_positions` — stores positions, moving any table that already had one.
- `dbml_clear_layout` — forgets one document's positions, so the auto-layout places all of it again.
- `dbml_assist` — runs one of three AI modes over the document's text.
- `dbml_list_connections` — one workspace's saved databases (`workspaceId`). Never carries a password.
- `dbml_save_connection` — creates or updates one in the workspace it names (`workspace_id`, required;
  another workspace's id moves it); a blank password leaves the stored one alone.
- `dbml_delete_connection` — removes it, and the password with it.
- `dbml_test_connection` — opens the connection and closes it.
- `dbml_introspect_database` — reads the schema, as structured data rather than as DBML.

## The `@dbml/core` boundary

`frontend/src/lib/dbml/parse.ts` is the only module that imports the parser. It is 15 MB minified
— four times Monaco — so everything that reaches it sits behind a `lazy()`: `DbmlView` in
`App.tsx`, and `DbmlPreview` in `EditorPane.tsx`. **The invariant is that it stays out of the eager
`index` chunk**, and importing `parse.ts` from anything eager is what would undo it.

It is not a chunk of its own: both lazy entries need the parser, so Rollup hoists it into the chunk
they share, along with whatever else those two have in common. That chunk takes its name from
whichever module Rollup picks — at the time of writing, `DbmlViewportControls`, which is thirty
lines. The name is cosmetic and the size in the build output is the parser. `vite.config.ts`
deliberately declares no `manualChunks`, so this is the arrangement to read rather than one to pin.

**It parses with the `dbmlv2` grammar**, not the `dbml` one — see `DBML-019`. Both are in the
package; the second is the compiler that replaced the first, and it is a superset.

The parser does not throw plain `Error`s. Invalid DBML raises a `CompilerError` shaped as
`{ diags: [...] }`, so `String(e)` and `e.message` both produce `[object Object]`; `formatParseError`
unpacks it into the positioned `message (line:column)` the editor shows. That unpacking is pinned by
`parse.test.ts`, which carries it because it broke across the 8→9 major bump.

## Rules

### DBML-001 A document is found by walking the folder, not by asking git
**Implementation**: `backend/dbml/documents.go` (`ListDocuments`)
**Behaviour**: `dbml_list_documents` walks `rootPath` for files ending in `.dbml`, compared
case-insensitively, and returns them project-relative, sorted, with `/` separators on every
platform. It prunes rather than filters: a directory in `PrunedDirectories` (`.git`, `node_modules`,
`bin`, `obj`, `dist`, `build`, `out`, `target`, `.venv`, `venv`, `__pycache__`, `vendor`, `.next`,
`.nuxt`, `.svelte-kit`, `.gradle`, `.idea`, `.vs`, `Pods`, `DerivedData`) is never read from disk.
**Inputs / outputs**: `rootPath: string` → `Result<Vec<string>, string>`.
**Edge cases**: capped at `MaxDocuments` (2 000) and `MaxDepth` (24). Symlinked directories are
skipped, not followed — depth alone bounds a loop, but a link pointing back up the tree would report
the same file under two paths, and each is a distinct layout key. A directory that cannot be read is
skipped rather than failing the listing. A missing `rootPath` throws `no such folder: {path}`.
**Frontend dependency**: `frontend/src/lib/ipc/commands.ts` (`dbmlListDocuments`),
`frontend/src/state/dbmlStore.ts`.
**Markers**: none. It does **not** reuse `Files/RepoWalk.cs`, which is the obvious thing to reach
for: that one takes an open `LibGit2Sharp.Repository` because it prunes through
`Repository.Ignore.IsPathIgnored`, and a schema designer has to work in a plain folder (`GIT-039`).
The fixed prune list is the substitute for gitignore rules, and it means a `.dbml` under
`node_modules` — a dependency's, not the user's — is never offered.

**The picker groups what this returns by folder** (`DIAG-018`), which is where the rule that this
walk recurses becomes visible to the user: `facturacion/pedidos` typed into the new-document field
has always created the folder, and the picker used to list the result as one flat string among the
rest. It shares `groupByFolder` with the diagram editor, and moved from a native `<select>` to the
shared `Select` to get the grouped headings. Still a select, not a tree — the reasoning in
`DIAG-018` is this document's reasoning, written down there because that is where it was acted on.

**Go port**: the "skip symlinked directories" half comes free, because `filepath.WalkDir` reads
entries through `lstat` and a link to a directory is therefore not a directory to it. The rule is
still worth stating — it is what stops one document being reported under two paths, and each path
is a distinct layout key — so it is pinned by two tests rather than left to the library.

---

### DBML-002 The buffer is the source of truth while a document is open
**Implementation**: `frontend/src/state/dbmlStore.ts` · `frontend/src/components/dbml/DbmlView.tsx`
**Behaviour**: Opening a document reads it into `source` and marks it clean, and loads its stored positions in
parallel (`DBML-005`); a layout that cannot be read still opens the document, auto-laid out, with the
failure reported once. The diagram is parsed
from `source` on every change, not from disk, which is what makes it live. `save` writes the buffer
through `write_file_text` and clears `dirty` — **comparing against the text that was written**, not
against the current buffer, so an edit made while the write was in flight stays dirty instead of
being silently lost at the next document switch. `Mod+S` inside the editor saves.
**Inputs / outputs**: internal store state; the IO is `read_file_text` / `write_file_text`, both
repo-scoped through `PathGuards.ResolveWithinRepo` with the project folder as the root.
**Edge cases**: a read that resolves after the user picked another document is discarded, the same
guard `repoStore.setRepoPath` applies to its refreshes. A read that fails closes the document rather
than leaving an empty one open under its name. Saving a clean buffer writes nothing. The store is
reset when the selected project changes, because the module is repo-scoped.
**Frontend dependency**: none outward; this is renderer-internal.
**Markers**: none.

---

### DBML-003 A new document's name is validated before anything is written
**Implementation**: `frontend/src/lib/documentPath.ts` ·
`frontend/src/components/dbml/NewDbmlModal.tsx`
**Behaviour**: `normalizeDocumentPath` appends `.dbml` when it is missing (so "orders" and
"orders.dbml" name one file), normalises `\` to `/`, collapses repeated and trailing separators, and
refuses four things by discriminated reason rather than by message: `empty`, `absolute`, `escapes`
(any `.` or `..` segment) and `invalidChar` (`< > : " | ? *`, and any control character). The store
adds `exists`, compared **case-insensitively** because macOS and Windows both are. A created
document starts with a one-table starter schema, not empty.
**Inputs / outputs**: `string` → `{ ok: true, relPath } | { ok: false, reason }`.
**Edge cases**: a name that is only the extension (`.dbml`) is `empty`. A lone `/` is `absolute`,
which is the more useful of the two things to report. A Windows drive letter (`C:/x`) is caught by
the `:` in the invalid-character set.
**Frontend dependency**: the reasons are keys into `frontend/src/lib/i18n/translations.ts`
(`dbml.error.*`), both locales.
**Markers**: none. The validation is duplicated with `PathGuards.ResolveNewPath` on purpose: the
sidecar's refusal is correct but arrives as a raw error string, while this one arrives as a labelled
field under the input. The sidecar's guard stays the boundary; this one is the message.

---

### DBML-004 The module is repo-scoped but needs no repository
**Implementation**: `frontend/src/lib/modules.ts` ·
`frontend/src/components/layout/ContextPanel.tsx`
**Behaviour**: `dbml` is registered with `scope: "repo"` — it follows the selected project and
reloads when it changes — and deliberately **without** `requiresGit`, so it stays available in a
plain folder (`GIT-039`). Its context panel is `null`: the document picker is in its own toolbar,
and the column beside it is where the diagram needs the width. Shortcut `Mod+5` (`view.dbml`).
**Inputs / outputs**: none.
**Edge cases**: with no project selected the view renders its empty state rather than an error.
**Frontend dependency**: adding the registry entry forces `MODULE_VIEWS` (`App.tsx`) and
`MODULE_PANEL` (`ContextPanel.tsx`) to gain a `dbml` key or stop compiling — the coupling
`lib/modules.ts` documents.
**Markers**: none.

---

### DBML-005 Positions persist per document, and outlive their tables
**Implementation**: `backend/dbml/store.go` (`LoadLayout`, `SavePositions`, `ClearLayout`)
**Behaviour**: Only positions a person set are stored, one row per `(project_id, rel_path,
table_key)`; every other table is placed by the auto-layout (`DBML-007`) each render. A save is a
**single multi-row `INSERT … ON CONFLICT`**, so it is atomic without a transaction: one that fails
leaves the previous layout intact rather than half of the new one. A key repeated within one save
keeps its last position. `dbml_clear_layout` removes one document's rows; the cascade from `projects`
removes a project's.
**Inputs / outputs**: `dbml_load_layout(projectId, relPath)` → `[{ table_key, x, y }]`, ordered by
`table_key`. `dbml_save_positions(projectId, relPath, positions: [{ table_key, x, y }])` → `null`.
`dbml_clear_layout(projectId, relPath)` → `null`. The position objects keep their snake_case keys in
both directions — they are rows sent back, the exception `ApiCommands` documents.
**Edge cases**: an empty save writes nothing. A position with a blank `table_key` refuses the whole
save with `a position is missing its table_key` and writes nothing. More than `MaxPositions` (2 000)
is refused. A save for a project that does not exist fails on the foreign key, surfaced as SQLite's
own `FOREIGN KEY constraint failed`. **Rows are not pruned** for tables the document no longer
declares: renaming a table and undoing the rename must not cost its position, and the layout ignores
keys it has no table for. Moving a document within the project changes `rel_path` and so loses its
layout; the auto-layout places it again.
**Frontend dependency**: `frontend/src/lib/ipc/commands.ts` (`dbmlLoadLayout`, `dbmlSavePositions`,
`dbmlClearLayout`), `frontend/src/types/domain.ts` (`DbmlTablePosition`).
**Markers**: none. Owned table documented in `03-storage.md`.

---

### DBML-006 One parser, one model
**Implementation**: `frontend/src/lib/dbml/parse.ts` · `frontend/src/lib/dbml/model.ts` ·
`frontend/src/lib/dbml/identifiers.ts`
**Behaviour**: `parseDbmlModel` turns DBML text into plain data: tables keyed `schema.table` in lower
case (unqualified ones filed under `public`), columns with their written type (arguments included),
`pk`, `notNull`, `unique`, `increment`, default and note, indexes, references whose two ends carry
`relation` `1` or `*` plus `onDelete`/`onUpdate`, and enums. The Editor preview reads that same
model — there is one walk of the parser's output, not two.
`identifiers.ts` holds the three rules that are *about* names rather than about parsing — the
default schema, `tableKey`, and the quoting a name needs to be written back out — because
`editDbml.ts` and `emitDbml.ts` both need them and neither can afford to import 15 MB of parser to
get them. `parse.ts` re-exports the first two, so its surface is unchanged.
**Inputs / outputs**: `string` → `{ ok: true, model } | { ok: false, error }`.
**Edge cases**: blank input returns an empty model without invoking the parser. Invalid DBML returns
the positioned message from `formatParseError`, never a throw. A default written as an expression
keeps its backticks, so it cannot pass for a string literal. `users` and `public.users` produce the
same key, so a stored position does not depend on how a reference spelled the table.
**Frontend dependency**: `components/editor/DbmlPreview.tsx`,
`components/dbml/DbmlView.tsx`.
**Markers**: none.

---

### DBML-007 The auto-layout separates, and never covers what a person placed
**Implementation**: `frontend/src/lib/dbml/layout.ts`
**Behaviour**: A reduced Sugiyama. Tables split into connected components; a table's column is the
length of its longest foreign-key chain, so a referenced table always sits left of the tables that
point at it (`<` reverses the written direction; `-` and `<>` keep it). Each column is reordered by
the barycenter of its neighbours over four sweeps to reduce crossings, and centred against the
tallest. Larger components come first; tables with no relationship go to a square grid underneath.
Card size is derived from the model — width 260, height `36 + max(1, columns) × 26 + 8` — which is
what lets the layout run without a DOM. Gaps are deliberately generous: 160 between columns, 56
between stacked cards, 120 between components.
**Inputs / outputs**: `(model, pinned: Map<table_key, {x, y}>, options?)` → `Map<table_key, rect>`.
**Edge cases**: a pinned table keeps exactly its stored coordinates; every free table is then pushed
down, in reading order, past any card closer than the row gap — so a table added to the document
lands in free space. A cycle is broken where it is met, deterministically. A pin for a table the
document no longer declares places nothing. The same model always produces the same picture.
**Frontend dependency**: the schema canvas.
**Markers**: none.

---

### DBML-008 The canvas moves only what is being dragged, and keeps the last picture that parsed
**Implementation**: `frontend/src/components/dbml/DbmlCanvas.tsx` ·
`frontend/src/lib/canvas/viewport.ts` · `frontend/src/components/dbml/DbmlView.tsx` ·
`frontend/src/state/dbmlStore.ts` (`placeTable`, `arrangeAll`)
**Behaviour**: Cards are drawn at the rectangles `computeLayout` returns, from the same geometry
constants. A press on a card's header becomes a drag past `DRAG_THRESHOLD`; **during the drag only
that card moves**, and the layout is recomputed once, on drop — recomputing on every move would let
the push-down rule (`DBML-007`) shove other cards around under the cursor. The drop goes through
`placeTable`, which rounds to whole pixels, updates memory and persists; a save that fails keeps the
card where it was dropped and reports it. The header is a focusable button: arrow keys nudge the table
16 px, 64 px with Shift — the keyboard route to what a drag does. Dragging the background or scrolling
pans; Ctrl/Cmd + wheel zooms around the cursor, between 0.2× and 2×, through a native non-passive
listener, because React registers `onWheel` as passive and could not stop the window from zooming
instead. The view fits itself once per document, and a fit never zooms past 1×. While the buffer does
not parse, the canvas keeps the last model that did and shows the positioned error over it, so typing
does not blank the diagram or reset the zoom. "Arrange automatically" asks for confirmation only when
the document has positions set by hand.
**Inputs / outputs**: none on the wire beyond `DBML-005`.
**Edge cases**: a zoom keeps the diagram point under the cursor fixed (asserted in `viewport.test.ts`).
Fitting an empty diagram or a zero-sized view yields the identity view. A document with no tables shows
an empty state instead of a canvas.
**Frontend dependency**: none outward.
**Markers**: none. Not unit-tested as a component — the renderer's Vitest runs without a DOM — which is
why the arithmetic lives in `viewport.ts`, `layout.ts` and `edges.ts`; the drag itself is verified in
the running app. What a card can *change* is `DBML-028`, and keeping the last picture that parsed is
exactly why editing through one is refused while the buffer does not.

---

### DBML-009 A relationship line attaches to the column it names
**Implementation**: `frontend/src/lib/dbml/edges.ts` (`columnAnchorY`)
**Behaviour**: A line meets a card at the vertical centre of the row of the column its reference names —
`header + index × row + row / 2`. Reading which column references which is the point; a line to the
middle of the card, which is what the Editor preview draws, cannot say it. `DBML-012` builds the line
from these anchors.
**Inputs / outputs**: `(rect, table, column name)` → `y`.
**Edge cases**: a column the card does not show anchors at the header. A composite reference anchors at
its first column.
**Frontend dependency**: `frontend/src/lib/dbml/routing.ts`.
**Markers**: none.

---

### DBML-010 Table names become nouns in the language they are written in
**Implementation**: `frontend/src/lib/dbml/inflect.ts`
**Behaviour**: `splitWords` reads snake, kebab, camel and Pascal case alike. Singular and plural follow
Spanish or English rules plus short exception lists; Spanish gender comes from the ending plus
exception lists. `nounFor` keeps a name that already reads as plural as its own plural (`animal_vacunas`
stays "animal vacunas"); English inflects only the last word, its head; Spanish singularises every word
and takes the gender from the first. `guessLanguage` scores the schema's table **and column** names for
Spanish and English markers and falls back to the interface language on a tie — the nouns must follow
the names, since Spanish rules never turn `users` into "user".
**Inputs / outputs**: identifier + `"es" | "en"` → `{ singular, plural, gender }`.
**Edge cases**: a Spanish `-e` singular after a consonant cluster takes only `-s` (`detalles`, `nombres`,
`clientes`); `-iones` singularises with its accent (`canciones` → "canción"); a final-syllable stress
mark falls away in the plural (`almacén` → "almacenes").
**Frontend dependency**: `frontend/src/lib/dbml/relationPhrase.ts`, `DbmlCanvas.tsx`.
**Markers**: none. Heuristic by design — table names are a narrow vocabulary, and a wrong guess costs an
awkward word in a tooltip, never a wrong diagram. Some words take the rule's answer rather than the
right one (`meses` → "mese", `sedes` → "sed").

---

### DBML-011 Every relationship reads in both directions
**Implementation**: `frontend/src/lib/dbml/relationPhrase.ts` ·
`frontend/src/lib/i18n/translations.ts` (`dbml.relation.*`)
**Behaviour**: One-to-many (`>` or `<`): "Cada {uno} puede tener muchos {muchos}" and "Cada {muchos}
pertenece a un {uno}" — or "puede pertenecer a" when any foreign-key column is nullable and not a
primary key. One-to-one (`-`): the side written first belongs to the other, which has at most one of it.
Many-to-many (`<>`): "puede relacionarse con muchos" in both directions. The quantity word agrees with
its noun's gender through keys of its own (`un`/`una`, `muchos`/`muchas`; English uses "one"/"many" for
both), so the wording stays in `translations.ts` while this module only chooses the sentence and
inflects its nouns.
**Inputs / outputs**: `(ref, tables by key, names language)` → `{ kind, sentences: [two] }`, rendered
through the caller's translator.
**Edge cases**: a foreign-key column the table does not declare is treated as required — claiming an
optionality the document does not state would be the worse mistake. A reference to a table not in the
document yields nothing.
**Frontend dependency**: `DbmlCanvas.tsx`.
**Markers**: none.

---

### DBML-012 Relationship lines are orthogonal and never run through the two cards they join
**Implementation**: `frontend/src/lib/dbml/routing.ts`
**Behaviour**: A line leaves its card horizontally at the anchor, turns once into a vertical lane and
enters the other card horizontally. When the cards are at least `2 × STUB` (48) apart horizontally the
lane is in the gap and the ends are the facing sides; otherwise — overlapping horizontally, too close to
turn, or a table referencing itself — both ends leave on the right and the lane runs outside both cards.
Lines sharing a gap are spread 12 px apart around its centre, ordered by their starting row so
neighbours do not swap and cross; lanes outside stack outward. Corners are rounded (radius 8, never more
than half a segment). Each end carries its cardinality outside the card: a bar at a `1`, a crow's foot
at a `*`.
**Inputs / outputs**: `(refs, tables by key, rects by key)` → `[{ id, from, to, points, d, label, markers }]`.
**Edge cases**: rows that line up give a single straight segment. A reference to a table not on the
canvas draws nothing.
**Frontend dependency**: `DbmlCanvas.tsx`.
**Markers**: none. Known limit: a lane between two cards can pass behind a third card placed inside that
gap by hand. Cards are drawn above lines, so the line is hidden there rather than drawn over the card.

---

### DBML-013 A relationship explains itself on hover or focus, and is silent at rest
**Implementation**: `frontend/src/components/dbml/DbmlCanvas.tsx`
**Behaviour**: Each line has an invisible 14 px hit stroke. With the pointer over it — or keyboard focus
on it, since every line is in the tab order and labelled with its two sentences for screen readers — the
line thickens, the others dim, the two tables it joins take the accent border, and a tooltip shows
`from.columns → to.columns`, both sentences (`DBML-011`) and the `ON DELETE` / `ON UPDATE` actions when
the reference declares them. Nothing is shown at rest. The tooltip follows the pointer; for keyboard
focus it sits at the middle of the line's lane. Nouns are inflected in the schema's guessed language;
the sentences around them follow the interface language.
**Inputs / outputs**: none on the wire.
**Edge cases**: no tooltip appears while a card is being dragged or the background panned. The tooltip is
kept inside the canvas, flipping above the pointer near the bottom edge. A reference edited away while
its tooltip is open closes it.
**Frontend dependency**: none outward.
**Markers**: none. A table's or a column's `note` uses the same bubble and the same one-at-a-time
state — see `DBML-029`.

---

### DBML-014 SQL export is delegated, and an empty result is a failure
**Implementation**: `frontend/src/lib/dbml/exporters/sql.ts`
**Behaviour**: PostgreSQL and SQL Server come from `@dbml/core` itself: parse the buffer, hand the
model to `ModelExporter.export`, return the SQL with a trailing newline. Invalid DBML raises the same
positioned message the canvas shows, before any dialog opens.
**Inputs / outputs**: `(source, "postgres" | "mssql")` → SQL text; throws otherwise.
**Edge cases**: an empty document is refused. A result that is blank is refused too — **`prisma` is
not routed through here for exactly that reason**: `ModelExporter.export(db, "prisma")` does not
throw for a target it does not know, it returns an empty string, which would be written out as a
successful export of nothing.
**Frontend dependency**: `components/dbml/ExportDbmlModal.tsx`.
**Markers**: none.

---

### DBML-015 The Prisma schema is written here, and never guesses silently
**Implementation**: `frontend/src/lib/dbml/exporters/prisma.ts`
**Behaviour**: Emitted from the canonical model for one of two providers (`postgresql`,
`sqlserver`). Types map per provider (`varchar(n)` → `@db.VarChar(n)` or `@db.NVarChar(n)`, `text` →
`@db.Text` or `@db.NVarChar(Max)`, `uuid` → `@db.Uuid` or `@db.UniqueIdentifier`, numeric precision
kept, and so on). `increment` becomes `@default(autoincrement())`; `now()`-shaped expressions become
`@default(now())`, UUID generators `@default(uuid())`, anything else `@default(dbgenerated(...))`.
Both ends of every relation are written, which DBML does not have: the foreign-key side carries
`@relation(fields:, references:)` with the referential actions, the other side gains the list — or,
for one-to-one, the optional single field. A many-to-many becomes Prisma's implicit form: a list on
each side and no foreign key. Named schemas are declared (`schemas`, `previewFeatures`, `@@schema`)
rather than silently collapsing every table into `public`.
**Inputs / outputs**: `(model, provider)` → Prisma schema text.
**Edge cases**: **a composite primary key arrives as an index with `pk` set, not as flagged
columns** — reading the column flag alone is what left a join table's columns optional and its key
missing, so the key is resolved from both. A foreign key inside the primary key is required whatever
its `not null` says. Two references between the same pair of tables, and any self-reference, get a
relation name, without which Prisma cannot tell them apart. A relation field whose name a column
already uses is suffixed. A type with no Prisma equivalent becomes `String` under a
`/// TODO:` line naming the SQL type; an expression index becomes a `///` note.
**Frontend dependency**: `components/dbml/ExportDbmlModal.tsx`.
**Markers**: none. The inverse field names come from `inflect.ts` (`DBML-010`), so they inherit its
heuristics — an awkward plural in a schema is a field name, never a wrong relation.

---

### DBML-016 The assistant is one command with three modes, and reaches for nothing
**Implementation**: `backend/dbml/assist.go` (`Assist`, `promptFor`)
**Behaviour**: `dbml_assist` takes `mode`, the document's text, and an instruction. The mode selects
one of three embedded system prompts and nothing else: `edit` is asked for the whole document
rewritten, with no prose and no fence; `review` judges the design; `explain` describes it. The two
that are read answer in Spanish, like every other AI answer the app shows. The ask rides on argv and
the schema on stdin (`AI-002`), and only `edit`'s reply goes through `StripCodeFence` — stripping a
review's first fenced block would eat a finding.

Routing is its own task key, `dbml`, so a schema can be pointed at a different model than a code
review (`XLANG-004`). The toolset is bound to the **empty list**, which the engines read as "no tools
at all": the model is handed the whole document and asked about that document, so a tool call could
only re-read what it already has or wander into a folder that need not be a repository. A user who
has set a toolset for the provider in Settings keeps it.
**Inputs / outputs**: `(mode, dbml, instruction?, runId?)` → DBML text for `edit`, Spanish markdown
otherwise.
**Edge cases**: an empty document is refused. A schema over 60 000 characters is refused rather than
truncated — `edit` is asked to return the whole document, so a dropped tail would come back as a
proposal that deletes every table past the cut. `edit` with a blank instruction is refused, because
applying nothing has no meaning; the other two stand on their own. The instruction is capped at
4 000 characters, by Unicode scalar. An unknown mode names itself in the error, which is what a
renderer/backend drift looks like from a log.
**Frontend dependency**: `components/dbml/DbmlAiModal.tsx`, `lib/dbml/assist.ts`.
**Markers**: none.

---

### DBML-017 A proposal is parsed before it is offered, and applied only to the buffer
**Implementation**: `frontend/src/lib/dbml/assist.ts` ·
`frontend/src/components/dbml/DbmlAiModal.tsx`
**Behaviour**: **Nothing the model returns is trusted to be DBML.** An `edit` reply is run through
the same parser the canvas uses (`DBML-006`) before the dialog offers it, so an engine that answers
with an apology, a fragment or half a document produces a rejected proposal rather than a corrupted
schema. `checkProposal` answers with one of four states — `ok`, `invalid`, `empty`, `unchanged` —
modelled as a union, so a proposal that must not be applied is not representable as one that can.

Accepting puts the text in the **editor buffer**, never on disk: the save button and Ctrl+Z keep
owning it, the same bargain `InlineEditWidget` makes. Review and explain answers are rendered as
sanitised markdown and can be applied to nothing.
**Inputs / outputs**: `(current, answer)` → `DbmlProposal`.
**Edge cases**: a reply identical to the document after normalising line endings and trailing
whitespace is `unchanged`, not an edit — the prompt tells the model to return the schema untouched
when it cannot apply the instruction, and offering that would produce a whitespace-only change. An
**open document that does not parse is not an error**: that is the state the editor is in for most
of an edit, and the proposal is still offerable with every table reading as added. The table delta
is shown above the diff because a model that obeys the format and returns three tables of seven has
lost the document in a way only a scrolled diff would reveal; a non-empty `removed` list is painted
as a danger chip. The rejected answer is shown verbatim under the error, so "it was rejected" and
"here is what it said" are not the same screen.
**Frontend dependency**: none outward.
**Markers**: none.

---

### DBML-018 One diagram, drawn in both places it appears
**Implementation**: `frontend/src/components/editor/DbmlPreview.tsx` ·
`frontend/src/components/dbml/DbmlCanvas.tsx`
**Behaviour**: The Editor's `.dbml` preview and the schema module draw with the **same** canvas. There
used to be two: `components/editor/DbmlDiagram.tsx` laid cards out in a `flex-wrap` and joined their
*centres* with straight dashed lines, over a second adapter (`lib/dbml/schema.ts`) that narrowed the
parser's model to what it drew. So the same file looked different depending on which door it was
opened through — no auto-layout, no column anchors, no relationship phrases — and a fix to the
diagram reached only one of them. Both files are gone, and with them their adapter's test, whose two
assertions `parse.test.ts` already made.

The shared zoom/fit cluster is `DbmlViewportControls`, whose `onArrange` is optional: re-arranging
means forgetting positions a person saved, and the preview has none.

**The cards edit here too.** They were read-only at first, on the reasoning that the Editor owns
this buffer and the preview has nothing to write into — which was wrong from the only side that
matters. Opening a `.dbml` from the file tree is how most people reach one, so the editing shipped
exactly where nobody was looking, and the feature was reported missing in the release that added it.
A buffer with an owner is not a buffer that cannot be written; it is one that has somewhere to
write. `EditorPane` passes `onChange`, which is the same setter Monaco's own edits go through, so a
card edit marks the tab dirty and is saved, undone and discarded like any other. "Go to its code"
switches a `preview`-only tab to `split` first — there is no editor to scroll in until it does — and
puts the caret on the table's name once that editor has mounted. A tab with no `onChange` still
draws a picture.
**Inputs / outputs**: `(content, path)` → the diagram. `path` is the canvas's `documentKey`, so
switching tabs re-fits.
**Edge cases**: the preview's drag is **ephemeral** — persistence is keyed on a project and a
document (`DBML-005`) and belongs to the schema module, which is the surface that has both. Nothing
is lost by it: `computeLayout` is deterministic, so reopening the file gives the same picture back.
The preview takes **no scroll ref** in split mode, unlike the Markdown one: the diagram is a pan/zoom
surface, not a vertical rendering of the text beside it, and syncing a scroll ratio to it moved the
picture for no reason a reader could connect to the line they were on.
**Frontend dependency**: `components/editor/EditorPane.tsx`.
**Markers**: none.

---

### DBML-019 The document is parsed with `dbmlv2`, and the old grammar was a ceiling
**Implementation**: `frontend/src/lib/dbml/parse.ts` (`GRAMMAR`)
**Behaviour**: `@dbml/core` ships two grammars. `dbml` is the original PEG parser; `dbmlv2` is the
compiler that replaced it, and it is a **superset** — everything the first accepts, plus the optional
cardinality operators (`<?`, `?>`) that mean "zero or one" rather than "exactly one".

Reading with the old one was a silent ceiling: those operators are what dbdiagram.io writes today,
and — the reason this changed — **what `@dbml/core`'s own SQL importer emits**. A PostgreSQL schema
with a nullable foreign key converts to `Ref: a.id <? b.a_id`, which the classic grammar rejected
with `Expected " " but "?" found`. Without the swap, `DBML-020` would have handed the app a document
it could not read.
**Inputs / outputs**: unchanged — `parseDbmlModel` still answers `{ ok, model }` or `{ ok, error }`.
**Edge cases**: the two disagree in exactly one place found: which schema a **cross-schema `Ref`** is
filed under. `parseDbmlModel` concatenates every schema's refs, so it never sees the difference. Both
report failures as `CompilerError { diags }` carrying a `location.start`, which is what
`formatParseError` unpacks — the message text differs between them, the shape does not.
**Frontend dependency**: none outward.
**Markers**: none.

---

### DBML-020 SQL import is delegated, and SQLite is refused rather than approximated
**Implementation**: `frontend/src/lib/dbml/importers/sql.ts`
**Behaviour**: PostgreSQL, MySQL/MariaDB and SQL Server DDL become DBML through `@dbml/core` itself:
parse the dialect, export as `dbml`. Nothing is hand-written — a DDL parser per dialect is exactly
the code not worth owning.
**Inputs / outputs**: `(sql, "postgres" | "mysql" | "mssql")` → DBML text with a trailing newline.
**Edge cases**: **SQLite is absent on purpose.** The parser offers `mysql`, `postgres`, `mssql`,
`snowflake`, `oracle` and `schemarb`, and has no SQLite grammar; feeding SQLite DDL to a neighbouring
dialect half-works, which is worse than saying no — a SQLite database is read by introspection
instead. An empty script is refused, and so is one that parsed but yielded no tables, which is what a
near-miss dialect produces: replacing the user's document with an empty one would be the silent
version of that. A syntax error carries its `(line:column)` into *their* SQL.
**Frontend dependency**: `components/dbml/ImportDbmlModal.tsx`.
**Markers**: none.

---

### DBML-021 The Prisma importer is written here, and round-trips with the exporter
**Implementation**: `frontend/src/lib/dbml/importers/prisma.ts`
**Behaviour**: `@dbml/core` has no Prisma grammar in either direction, so this is the mirror of
`exporters/prisma.ts`: a brace scanner over `model` and `enum` blocks, the shape the rest of the repo
uses for formats it owns. It reads `@@map`/`@map` (the real table and column names), `@@schema`,
`@id`/`@unique`/`@@id`/`@@unique`/`@@index`, optionality, `@default`, the native `@db.…` type — which
wins over the Prisma scalar, because that is the column's real type — and `@relation`, from which it
writes the `Ref:` lines. It ignores what is Prisma's own bookkeeping and has no database counterpart:
`generator`, `datasource`, `@updatedAt`, and `view`/`type` blocks.

**The two files are built to round-trip**, and a test asserts it: every SQL type emitted here is one
the exporter's `mapType` maps back, so a schema that goes out and comes in again is the schema it
started as rather than drifting a little on each pass.
**Inputs / outputs**: `(source)` → DBML text.
**Edge cases**: a relation field is **not** a column — `posts Post[]` and `author User` describe the
relation, not storage. Only the side carrying `@relation(fields:)` writes the `Ref:`; the other side
is the same relation seen from the far end, and writing both would draw every line twice. An implicit
many-to-many has no such side on either model, so it is recognised by its shape — a list on both ends
— and attributed to whichever model sorts first, so it is written once. A foreign key that is itself
unique is a one-to-one (`-`), anything else many-to-one (`>`). `@default` is read by **counting
parentheses, not by regex**: `dbgenerated("gen_random_uuid()")` has two levels and a string, and a
`[^)]*` pattern stopped at the first `)` and dropped every function-shaped default. Comments are
stripped with string literals respected, so the `//` in `@default("https://x")` is not one.
**Frontend dependency**: `components/dbml/ImportDbmlModal.tsx`.
**Markers**: none. The round-trip test is what found `DBML-015`'s enum-casing bug: the exporter
matched an enum case-insensitively and then emitted the column under the key it was found by, so
`enum Estado` produced a field typed `estado` — a Prisma schema that does not compile.

---

### DBML-022 Importing creates a document, and never overwrites the open one
**Implementation**: `frontend/src/components/dbml/ImportDbmlModal.tsx` ·
`frontend/src/state/dbmlStore.ts`
**Behaviour**: An import names a **new** `.dbml` file and opens it. "Import" and "replace what I am
looking at" are different asks and only one of them is reversible; the document that was open stays
exactly as it was. The content is converted **before** the file is named on disk, so a script that
cannot be read says so instead of leaving an empty document behind.

`createDocument(rootPath, name, contents?)` carries it: the same path the "new schema" dialog takes,
with the starter example as its default. Naming is `documentPath.ts` either way (`DBML-003`).
**Inputs / outputs**: pasted text or a file picked through `apiPickFile`; the file name defaults to
the picked file's stem, and only while the field is untouched — a name the user typed outweighs one
derived for them.
**Edge cases**: the module's other three actions need an open document; this one does not, and its
button is never disabled.
**Frontend dependency**: none outward.
**Markers**: none.

---

### DBML-023 A connection belongs to a workspace, and reading is all it can do
**Implementation**: `Dbml/Introspectors/` · `backend/dbml/store.go` (`UpsertConnection`,
`DeleteConnection`), `backend/dbml/commands.go` (`SaveConnection`, `DeleteConnection` — the
ordering; `ForgetWorkspace`) · `backend/storage/migrations.go` (`addWorkspaceToDBConnections`) ·
`backend/workspaces/commands.go` (`BeforeDeleteWorkspace`)
**Behaviour**: Five engines can be read: PostgreSQL, SQL Server, MySQL/MariaDB, SQLite and — added
here, with no C# original — InterSystems IRIS (`DBML-030`). A saved
connection carries what is needed to reach one — driver, host, port, database, username, TLS, and
`file_path` for the engine that is a file rather than a server.

**Read-only, structurally.** No introspector issues DDL or DML; a schema designer that could write
to the database a person pointed it at is a different and much more dangerous tool.

**The schemas it reads** (`db_connections.schemas`, added here with no C# original): on
PostgreSQL, SQL Server and IRIS a connection can name the schemas it reads, and the import reads
only those; `[]`, the default, reads every one. The table browser's explorer reads the same pick
(`26-db-browser.md` DBB-015).

**A connection belongs to a workspace** (`db_connections.workspace_id`), as the API client's
collections do: the repositories of one workspace talk to the same databases, and one client's
connections stay out of another's list. Until 4.4 they belonged to the machine.
- **Listing.** `dbml_list_connections` answers only the named workspace's.
- **Saving.** `workspace_id` is required, and a blank one is refused (`ErrNoWorkspace`). An id that
  is no workspace's is refused by the foreign key.
- **Moving.** Saving a connection with another workspace's id moves it. The id does not change, so
  its password, filed under `db-password:{id}`, goes with it untouched. The edit dialog offers it as
  a «Workspace» choice, for a saved connection only and only when there is more than one workspace.
- **Deleting the workspace.** The rows would go by cascade, but the passwords are in the OS
  credential store, which the cascade does not reach. So `delete_workspace` first calls the hook
  `BeforeDeleteWorkspace`, wired to `ForgetWorkspace`, which deletes each connection through
  `DeleteConnection` (credential first, then row). If the hook fails, the workspace is not deleted.
- **The connections from before.** Nothing says whose an existing one is. The
  `db_connections workspace` migration step gives each the oldest workspace by the app's own order
  (`sort_order, created_at`), as the API client's migration did, and the person moves it from its
  dialog. With no workspace yet the row keeps a null one, which no workspace lists, and a later
  launch gives it one (STORE-006). Nothing is deleted.

**Where they are managed follows from that scope.** Defining, editing, testing and deleting a
connection is its own module, **Tools → DB connections** (`dbconnections`, scope `workspace`),
listed beside the API client; like it, it is there once a workspace is active, with or without a
repository open. Creating and editing happen in a dialog over the browser (`ConnectionModal`,
`26-db-browser.md` DBB-013). The schema importer only *chooses* one, among the active workspace's
(`DbConnectionPicker`); its "Manage connections" button closes the dialog and opens that module, and
with nothing saved it says so and offers the same button. (Until 3.10 the whole form lived inside
the importer.)
**The table browser is the other reader of a connection** (`26-db-browser.md`). The introspector
above stays read-only. The browser, beside it in the same module, can write, but only to a
connection without the read-only mark, and only after the person has seen the SQL (DBB-002,
DBB-006, DBB-008). Its schema comes from this introspector (`dbml.IntrospectOpen`), and its errors
from the same scrub.
**Inputs / outputs**: the five `dbml_*_connection` / `dbml_introspect_database` commands.
**Edge cases**: an unrecognised driver is an **error**, unlike the AI engine catalogue which falls
back to Claude — a schema read with the wrong engine is not a degraded answer, it is a wrong one.
Deleting removes the credential **before** the row: a row that outlives its secret asks for the
password again, while a secret that outlives its row is one nothing will ever read or clean up.
Saving writes the row **before** the credential, so a failed insert cannot file a secret under an id
that does not exist.
**Frontend dependency**: `components/dbconn/DbConnectionsView.tsx`, `components/dbml/DbConnectionPicker.tsx`.
**Markers**: none.

---

### DBML-024 The password is the one thing that never crosses the boundary
**Implementation**: `backend/security/credentials.go` (`DBPasswordKey`), `backend/app/registry.go`
(`dbPasswords`), `backend/dbml/commands.go`
**Behaviour**: `db_connections` has **no password column**. The secret goes to the OS credential
store under `db-password:{id}` and is read only inside the sidecar, to build a connection string that
never leaves the process. `DbmlConnection` — the record that crosses IPC in both directions — has no
field for it, so this is enforced by the type rather than by care.

Keyed by the connection's id rather than by host or database name: renaming a host must not strand
the password, and two logins to the same server are two secrets.
**Inputs / outputs**: `password` travels renderer → sidecar only, on `dbml_save_connection`.
**Edge cases**: **a blank password means "leave what is stored"**, not "clear it". The renderer
cannot show what is held, so an untouched field arrives empty on every edit, and treating that as a
clear would wipe the secret each time somebody fixed a typo in the port. A failure to reach the
server reports the **driver's own sentence only** — several drivers put the connection string in
their exception, which would otherwise carry the password into a toast, a log and a bug report.
**Frontend dependency**: `lib/dbml/connectionError.ts`, and the `DB_CONNECTION_REFUSED: ` sentinel
in `13-cross-language-contracts.md`.
**Markers**: `VERBATIM` on the key format and on the sentinel.

**Go port**: `Connection` — the type that crosses the bridge — has no password field, so the rule is
enforced by the type rather than by every handler remembering it, and
`TestSavingAConnectionThroughTheBridgeNeverEchoesThePassword` marshals a saved connection and
asserts neither the word nor the secret appears. The two orderings (row before credential on save,
credential before row on delete) are pinned by tests that assert **what the credential store was
asked, in what order**, since neither ordering is observable from the result alone.

---

### DBML-025 The sidecar reports a schema; the renderer writes the document
**Implementation**: `frontend/src/lib/dbml/emitDbml.ts` · `backend/dbml/snapshot.go`
(`snapshotBuilder`)
**Behaviour**: `dbml_introspect_database` answers with a **structured snapshot**, not DBML text, and
`emitDbml` turns it into a document. So DBML emission lives in exactly one place — a pure function a
node test can call — instead of once per engine in C#, where nothing could test it without a server
and four copies would drift.

Between the two sits `DbmlSnapshotBuilder`, which is the other half of the same idea: every engine
answers the same five questions in its own dialect and *as rows*, so assembling those rows into a
schema is identical work done once. That is also what makes all four engines testable — a synthetic
row set proves the assembly without a PostgreSQL, a SQL Server and a MySQL to connect to.
**Inputs / outputs**: rows → `DbmlSchemaSnapshot` → DBML text.
**Edge cases**: a column is `pk` when a primary-key constraint names it, and `unique` only when a
**single-column** unique constraint does — a member of a two-column unique key is not unique on its
own. A single-column key produces **no index block**, because the column's own setting already says
it; a composite one does, because DBML has nowhere else to put it. The index backing a constraint is
reported by every engine alongside the constraint itself, and is dropped rather than drawn twice.
`NO ACTION` is dropped, since it is what every key that declares nothing reports. A relationship is
always written `>`: the snapshot carries a constraint, not a cardinality, and claiming one-to-one
from a foreign key alone would be a guess the database did not make.
**Frontend dependency**: `components/dbml/ImportDbmlModal.tsx`.
**Markers**: none.

---

### DBML-026 Each engine's catalogue, and what it takes to read it correctly
**Implementation**: `backend/dbml/engines.go` (PostgreSQL, SQL Server, MySQL),
`backend/dbml/sqlite.go`, `backend/dbml/introspect.go` (the dialling and the pooling rule)
**Behaviour**: Four query sets behind one interface, plus IRIS's, which is not a port and has its
own rule (`DBML-030`). **PostgreSQL** reads columns from
`information_schema` and everything else from `pg_catalog`, because that is the only place member
*order* survives — a composite foreign key read through `constraint_column_usage` comes back with its
columns unordered, which pairs the wrong ones together and is silent about it. It is also the only
engine with real enumerated types. **SQL Server** uses `INFORMATION_SCHEMA` for columns and `sys` for
keys, relations and indexes, for the same ordering reason (`sys.index_columns.key_ordinal`).
**MySQL** is the friendliest: `COLUMN_TYPE` already carries the arguments and `EXTRA` says
`auto_increment` outright; every query is scoped with `DATABASE()`, without which
`information_schema` returns every table on the server. **SQLite** reads `PRAGMA` functions, one
round trip per table, and is opened `ReadOnly` so a path that does not exist is refused rather than
created. **Every introspector turns connection pooling off.** For the servers it avoids holding a
socket open to a database the user reads once; for SQLite it is a correctness rule on Windows, where
`Microsoft.Data.Sqlite`'s default pool keeps the file open after the connection is disposed and an
open file cannot be moved, replaced or deleted — reading a schema left the user's own database locked
for as long as CoraFlow ran. Found by running the tests on a real Windows machine, where they could
not remove their own temp file.
The one exception, with no C# original, is the table browser's handle to a server, which keeps a
link idle while the person works (`browsingPool`, `26-db-browser.md` DBB-016); the import and the
connection test still open, read and close.
**Inputs / outputs**: a connection and its password → a `DbmlSchemaSnapshot`.
**Edge cases**: each engine reports defaults in its own wrapping and each is unwrapped — PostgreSQL's
`::cast`, SQL Server's doubled parentheses, SQLite's quotes; a PostgreSQL `nextval(…)` is dropped
because `increment` already says it. **SQLite's rowid alias requires a primary key of exactly one
INTEGER column**: read row by row, the first member of a composite key looked like one, and a join
table imported as `pedido_id INTEGER [pk, increment]` — found by importing a real database, fixed,
and pinned by a test. SQLite's `AUTOINCREMENT` is visible only in the stored DDL, which is why the
table's `sql` is read. PostgreSQL's increment flag is `is_identity = 'YES' OR COALESCE(column_default,
'') LIKE 'nextval(%'` — **the `COALESCE` is load-bearing**: without it a column with no default gives
`false OR NULL`, which is `NULL`, and every plain column failed to read. SQL Server's string defaults
arrive as `(N'…')`; the `N` Unicode prefix is stripped with the parentheses, or it reached the diagram
as part of the value. Both were found by running these introspectors against real servers
(`ServerIntrospectorTests`), which no synthetic row set could have caught.

**Go port.** Four drivers, all free and permissively licensed — `jackc/pgx` (MIT),
`go-sql-driver/mysql` (MPL-2.0), `microsoft/go-mssqldb` (MIT) and the `modernc.org/sqlite` (BSD-3)
this process already carried for its own database. None of the Azure packages `go-mssqldb` lists
reaches the build: `go list -deps` over this package names zero of them.

Three things this port decided or corrected:

- **`AUTOINCREMENT` is not read from the stored DDL.** It cannot apply to a column that is not
  already a rowid alias, so it adds nothing to the `increment` boolean the alias rule already
  settles — and reading it table-wide would have marked every column of such a table as
  incrementing. The rowid rule itself (a primary key of exactly one `INTEGER` column) is unchanged
  and pinned by three tests, including the `INT`/`BIGINT` near-misses.
- **SQLite reports a `UNIQUE` declaration only as an index**, with origin `u`, because it has no
  constraint catalogue to read one from. It is recorded as both a constraint and an index, so the
  builder's own rules decide what the column says and what the diagram draws. Without this a
  `email TEXT UNIQUE` column came back as not unique — the diagram losing a constraint the database
  does enforce. Caught by a test.
- **A constraint's backing index is dropped only when the constraint has one member.** Dropping
  every constraint-backed index — which the first version of the builder did — loses every
  **composite** unique key from the diagram, silently, since DBML has nowhere but an index block to
  put one. Also caught by a test.
- **SQL Server's keys query read a column its catalogue does not have.**
  - **The defect.** The port rewrote the C# query on `sys.indexes`
    (`is_primary_key = 1 OR is_unique_constraint = 1`) as one on `sys.key_constraints`. It
    distinguished primary from unique by `k.is_primary_key`, which that view has no column for.
  - **The effect.** Every SQL Server read failed with `Invalid column name 'is_primary_key'`, from
    the importer and from the table browser (`26-db-browser.md`). The cause was in the Go port, not
    in the 2.x original, so there was no behaviour to preserve.
  - **The fix.** It now reads `k.type = 'PK'`, the same set the C# query returned.
  - **How it was found.** On 2026-12-15, by `backend/dbbrowse/integration_test.go` against SQL
    Server 2022. The run also checked the snapshot: primary keys, and the relation with its
    `NO_ACTION` actions.

**SQL Server requires the process to run with globalization invariant mode off.**
`Microsoft.Data.SqlClient` refuses to open a connection under it — `Globalization Invariant Mode is
not supported`, with no switch to allow it and the upstream fix (`dotnet/SqlClient#3742`) on the
backlog. The repository had it on in `Directory.Build.props`, so SQL Server introspection failed for
every user; the third defect the real-server run found, and the only one no unit test could have
reached, because it is a property of the host process rather than of any code. It is off now, and
`Directory.Build.props` records why that is safe. Every catalogue query carries a 30-second timeout, for the server that accepts
the socket and then goes quiet.
**Frontend dependency**: none outward.
**Markers**: none.

---

### DBML-027 An edit changes the document's text, never a re-emission of its model
**Implementation**: `frontend/src/lib/dbml/editDbml.ts`
**Behaviour**: A brace scanner over the source records **where names are written** — each table's
header, alias and columns, each column's type and settings, every relationship endpoint (written as
its own `Ref` or inline on a column), and every `TableGroup` entry. The five operations are
replacements inside that text: `tableNameSpan`, `renameTable`, `renameColumn`, `retypeColumn` and
`removeTable`. Nothing is re-emitted from the model, so comments, blank lines and the order the
document was written in all survive an edit — re-emitting would hand back a file the user did not
write the first time they renamed a column. Edits are applied back to front so an earlier one never
moves a later one's offsets.

**Deleting a table takes its relationships with it, and this is not tidiness.** `@dbml/core` answers
a reference to a table it cannot find with `Table 'x' does not exist in Schema 'public'` — the whole
document then fails to parse, not just the dangling line. The same is true of a `TableGroup` entry,
which is why those are cut too. So a delete removes: the table's block; every `Ref` statement naming
it (and, in a `Ref { … }` block holding several, only the lines that did, unless all of them did);
every inline `[ref: …]` on another table's column that pointed at it, leaving the column and its
other settings intact; and every group entry naming it. A cut is grown to swallow its own
indentation and the blank line it would have left behind.

**A settings list is cut as a whole, never one entry at a time**, because a comma belongs to the
entry on each side of it: `[ref: > a.id, ref: > a.name]` computed one entry at a time produces two
cuts that both claim the comma, and the overlapping one is dropped — which left the first
relationship in place, pointing at a table that was no longer there. So the doomed entries of one
column are collected first, then cut in runs: a run followed by a survivor takes the separator after
it, a run that ends the list takes the one before it, and a list with no survivors takes its
brackets with it.

**Inputs / outputs**: `(source, table_key, …)` → the new source, or `null` when the target is not in
the document or the new name is blank.
**Edge cases**: an endpoint written through a table's **alias** resolves to that table, so a delete
takes it — but a rename leaves it alone, because the alias is not the name. Renaming a column also
rewrites the table's own `Indexes` entries, an index over a missing column being the same parse
error a dangling ref is. A name that cannot be written bare is quoted (`"order details"`). A brace
inside a note, a `''' … '''` block, a comment, an array type (`text[]`) and a parenthesised type
(`decimal(10, 2)`) are all read without ending the thing they sit in. A column called `note` or
`indexes` is a column: those words are keywords only when a `:` or a `{` follows them.
**Frontend dependency**: `components/dbml/DbmlView.tsx`.
**Markers**: none. Known limit: the scanner resolves a `TableGroup` entry by name only, so a group
that named a table through its alias is not rewritten — the edit is then refused by `DBML-028`'s
re-parse rather than committed wrong.

---

### DBML-028 A card is the second way to edit the document, and every edit is parsed before it lands
**Implementation**: `frontend/src/lib/dbml/cardEdit.ts` · `frontend/src/lib/dbml/useCardEditing.ts`
· `frontend/src/components/dbml/DbmlCanvas.tsx` (`DbmlCanvasEditing`) ·
`frontend/src/components/dbml/DbmlView.tsx` · `frontend/src/components/editor/DbmlPreview.tsx` ·
`frontend/src/components/editor/EditorPane.tsx` (`revealDbmlTable`)
**Behaviour**: The canvas takes an optional `editing` prop and is a picture without it. **Both
places the diagram is drawn pass it** — the schema module and the Editor's `.dbml` preview
(`DBML-018`) — through `useCardEditing`, which owns the rules while each host passes only what it
owns: how to read its buffer, how to replace it, and how to show a line of it. With it, each card
offers: **double-click** on the table's title, a column's
name or a column's type to edit it in place (Enter and blur commit, Escape abandons, the value is
selected on open); and a **menu**, opened by right-clicking anywhere on the card or by clicking the
`⋮` in its header — a right click alone would be the only way in, and a left click is what everyone
tries first, while the card's own left button is taken by the drag. The menu offers "go to its
code", which puts the caret on the table's name in the source pane and opens that pane if it was
collapsed; "rename table", which starts the same inline edit; and "delete table", which confirms
first and says how many relationships go with it.

**The canvas raises intents and decides nothing, and neither component holds a rule.** Every
decision the two of them make is a pure function in `cardEdit.ts` — whether an edit may land
(`planEdit`), whether a cell being left is a commit or a cancel (`inlineEdit`), how many
relationships a delete has to warn about (`relationsTouching`), and where a renamed table's position
moves to (`carriedPosition`) — for the same reason `documentPath.ts` is a module rather than a
function inside the new-document dialog: the renderer's Vitest has no DOM, so a rule left inside a
component is a rule nothing can test. What stays in the components is wiring.

`DbmlView` owns the buffer, and every intent goes through `applyEdit`, which refuses twice. It
refuses when the **current** buffer does not parse,
because the diagram deliberately keeps the last model that did (`DBML-008`) and a card can therefore
outlive the table it draws — editing through it would act on a document the user is halfway through
typing. And it refuses when the **result** does not parse, which is the bargain `DBML-017` already
makes for the assistant's proposals: renaming a table onto one that already exists is a reasonable
thing to attempt and an invalid document to keep, and the parser is what says so. Both refusals are
a toast; the buffer is untouched.

A rename carries the table's stored position over to its new key, since the key is the name
(`DBML-005`) and without it a card someone deliberately placed would jump to wherever the
auto-layout would have put it.
**Inputs / outputs**: none on the wire beyond `DBML-005`'s `dbml_save_positions`.
**Edge cases**: a table deleted from the source pane while its menu or its inline input is open
closes both. The delete re-reads the buffer after the confirmation dialog rather than closing over
it, because the source pane stays live while a dialog is open. Nothing is written to disk: an edit
lands in the buffer, so the save button and Ctrl+Z keep owning it.
**Frontend dependency**: none outward.
**Markers**: none. The rules are covered by `cardEdit.test.ts`; the **wiring** — which handler sits
on which element — is checked by mounting the component on its own in a throwaway page under the
dev server and driving it in a browser, since there is no DOM in the test run to do it from. What
was confirmed that way: hover a column and its note appears, right-click opens the menu on its first
item, arrow keys and Enter reach "delete", "rename" opens the inline input with the name selected,
Enter commits exactly once (the blur behind it does not commit again), Escape commits nothing,
leaving the cell commits, the header still drags the card — and, for the preview, that a delete
travels the whole way round: card → `onChange` → the tab's buffer → back in as `content`, with the
table gone, the inline `ref:` gone from the other table's column and its `not null` untouched.

**Checking the component is not checking the feature.** The first version of this rule was verified
exactly that way and still shipped unreachable, because the *host* that users actually open —
`DbmlPreview` — was the one not passing `editing`. Drive the path, not the widget.

---

### DBML-029 A note is read where it was written
**Implementation**: `frontend/src/components/dbml/DbmlCanvas.tsx` ·
`frontend/src/lib/canvas/viewport.ts` (`overlayAt`)
**Behaviour**: A table or column that carries a `note` shows a small mark beside its name, and
pointing at the row — or at the header, for a table's note — shows the note in the same bubble a
relationship uses. The mark is focusable and labelled with the note itself, for the reason every
relationship line is (`DBML-013`): something you can only learn by pointing at it is something a
keyboard user never learns. The bubble is placed once, where the pointer entered, rather than
following it: a row is a few pixels tall, and only a line long enough to cross the diagram needs a
bubble that tracks the cursor.
**Inputs / outputs**: none on the wire.
**Edge cases**: a note and a relationship never show at once — one bubble, one state. Nothing is
shown while a card is being dragged or the background panned. A note written as a `''' … '''` block
keeps its line breaks in the bubble. Placing the bubble is `overlayAt`, shared with the card menu
and tested in `viewport.test.ts`: the panel's width is real, its height is an estimate, and the
estimate only decides whether it flips above the pointer — so being generous costs an early flip
and never a bubble off the bottom of the canvas.
**Frontend dependency**: none outward.
**Markers**: none.

### DBML-030 InterSystems IRIS is reached through InterSystems' own ODBC kit, fetched on first use
**Implementation**: `backend/irisodbc/` (`Kit.Ensure`, `Kit.Open`) · `backend/dbml/engines_iris.go`
· `backend/dbml/introspect.go` (`dialer`, `ready`) · `Deps.TestConnection`, `Deps.Introspect`,
`Deps.OpenForBrowsing` · `DbConnectionsView.tsx`
**Not a port.** There is no C# original, no `BUG-*` and no `AMBIGUOUS-*`. Every rule below was
decided here and **measured** against IRIS Community 2026.1.0 (arm64) with the 2026.2 kit, on
2026-12-15; InterSystems' online documentation could not be read by a tool, so nothing here rests
on it.
**Behaviour**:
- **The driver.** InterSystems publishes no Go driver. The connection goes through its official
  ODBC driver, loaded at run time by `github.com/slingdata-io/godbc` (MIT, pure Go over `purego`).
  - No cgo and nothing linked at build time: a Mac without ODBC still starts CoraFlow.
  - `alexbrainman/odbc` was rejected because it links `libodbc` through cgo, so CoraFlow would not
    start on a Mac without unixODBC.
- **The kit.** The first IRIS connection fetches `ODBC-2026.2.0.221.0-macos.tar.gz` from
  `intersystems-community/iris-driver-distribution`.
  - **Pinned.** The URL names a commit, not `main`: the repository deleted older kits once, and a
    commit keeps what it held.
  - **Checked.** The archive must hash to the SHA-256 written in `kit.go`, or nothing is kept. The
    server's word is never asked.
  - **Two files.** Only `bin/libodbc.2.dylib` (the unixODBC driver manager the kit ships) and
    `bin/libirisodbcur6435.so` (InterSystems' driver) are taken out, by exact name. Both are arm64
    and depend on system libraries only.
  - **Where.** `{base}/drivers/iris-odbc/<version>/`, written through a staging folder renamed into
    place, so an interrupted fetch leaves nothing that counts as a kit. Nothing outside CoraFlow's
    folder is touched and no password is asked: this is the second named exception to "the app
    never installs anything" (`21-requirements.md`).
  - **Platforms.** macOS on Apple silicon only. Elsewhere IRIS is refused with
    `ErrUnsupportedPlatform`; Windows still builds.
- **Loading.** godbc chooses its driver manager from `GODBC_LIBRARY_PATH`, read once per process.
  - `Kit.Open` sets the variable for the first `sql.Open` only and puts the previous value back.
    A child process started in that instant would inherit a path; that is not a credential
    (SEC-007).
  - godbc keeps a failed load, and `purego` panics on a missing symbol. So the kit is on disk
    before godbc looks, and such a panic is recovered and kept: IRIS then answers that CoraFlow
    must restart.
- **The connection string, as the driver reads it.**
  - `DRIVER={<path>};HOST=…;PORT=…;DATABASE=<namespace>;UID=…;PWD=…`.
  - `DATABASE`, not `NAMESPACE`, names the namespace. The kit's template says `Namespace`, which
    only a DSN file reads; in a connection string it is ignored, and the login fails as `Access
    Denied`.
  - **No value is braced.** This driver does not implement ODBC's `{…}` quoting: it keeps the
    braces as part of the value. Unbraced, every character arrives intact (`}`, `{`, `=`, spaces,
    UTF-8) except `;`. So a `;` in the host, namespace, user or password is refused before
    connecting, naming the field and not the value.
  - The driver manager, not the driver, reads `DRIVER`, and it does honour braces.
  - Defaults: port 1972 (the superserver) and namespace `USER`.
- **TLS is refused** (`ErrTLSUnsupported`), and the form disables the checkbox for IRIS. The kit
  encrypts only through a configuration file named by `ISC_SSLconfigurations`, an environment
  variable every agent's terminal would inherit; it is an open question in the harness.
- **The catalogue.** Everything comes from `INFORMATION_SCHEMA`.
  - **Tables.** Only `TABLE_TYPE = 'BASE TABLE'`. IRIS's own (`%Library`, `%SYS`, …) are
    `SYSTEM TABLE`. The `Ens_*` schemas of interoperability are base tables and are kept: in a
    Health Connect namespace their message headers and logs are what a person opens the browser
    to read.
  - **Member order** comes from `KEY_COLUMN_USAGE.ORDINAL_POSITION`, which also carries the
    referenced column on each row, and from `INDEXES.ORDINAL_POSITION`.
  - **Identity.** `IS_IDENTITY` or `AUTO_INCREMENT` is `increment`. Its default, the generator
    `$i(^…)`, is dropped.
  - **Types.** `DATA_TYPE` comes without arguments, so length, precision and scale are added:
    `varchar(120)`, `numeric(10,2)`.
  - **Defaults** are stored as the class compiler wrote them: a string in ObjectScript's double
    quotes (`"hola"`, with `""` for a quote), and `CURRENT_TIMESTAMP` as
    `##class(%Library.PosixTime).CurrentTimeStamp(0)`. Both are read back.
  - **The IDKEY echo.** A primary key that is also the row's identity is reported twice: as the key
    (`IDKEYField_As_PKey`) and as the unique `IDKEY`. A unique constraint over exactly a table's
    primary-key columns is dropped; a table with an `IDKEY` and no primary key keeps it.
  - **Foreign tables** (`CREATE FOREIGN TABLE … SERVER s TABLE 'schema.table'`, since
    2026-12-16; `engines_iris_foreign.go`). IRIS lists one as a base table but declares no
    constraint for it, so read as above it has no key and no reference. Measured on IRIS 2026.2 with
    a JDBC foreign server to SQL Server 2022:
    - `INFORMATION_SCHEMA.FOREIGN_TABLES` names each one's server (`SERVER_SCHEMA.SERVER_NAME`) and
      its remote table, in `PARAMETERS` as `TABLE="siniestro.Siniestro"`. One defined by a query,
      or named without a schema, is left as IRIS declares it.
    - Per server, two pass-through reads (`THROUGH SERVER s SELECT …`) of that server's standard
      `INFORMATION_SCHEMA`: the primary and unique keys, then the references, each member with its
      position. `THROUGH` takes no parameter, so the remote schemas are quoted literals.
    - **Every name is cast to `VARCHAR(128)`.** SQL Server's catalogue answers in `NVARCHAR`,
      which the pass-through hands the ODBC kit as a type it does not name: every name arrived
      empty, the positions intact. A `VARCHAR` arrives whole. MySQL spells that cast `CHAR`, so a
      MySQL server behind a foreign table leaves its tables without keys.
    - Each remote key lands on the foreign table that projects it; a column is matched by name,
      exactly, else without regard to case. A key with a member the table does not show is
      dropped whole, and a reference whose target is not a foreign table read is dropped.
    - The snapshot marks the table `foreign: {server, table}`; the browser reads it, never writes
      it (`26-db-browser.md` DBB-007).
    - **Nothing here fails the read.** An IRIS without `FOREIGN_TABLES`, a server that is down or
      refuses the pass-through (it needs `%Gateway_Object:USE`) leaves its tables without keys.
- **In the table browser** (`26-db-browser.md`): IRIS quotes with `"`, binds `?`, pages with
  `TOP` and drops the rows before the page (DBB-001: a foreign table hands `LIMIT` to the server
  behind it, which SQL Server refuses), and inserts `DEFAULT VALUES`. A read runs in a transaction
  that is always rolled back, as on SQL Server, and a `BIT` is shown as `1`/`0`, the only spelling
  it accepts back.
**Edge cases**:
- A host that does not answer fails after the driver's own ten seconds.
- A wrong password is `Access Denied (native error: 417)`, and an unreachable port is
  `Communication link failure (native error: 461)`. Neither carries the connection string.
- The driver runs inside CoraFlow's process: a crash in it ends CoraFlow, and `safego` cannot
  recover a signal raised in C.
**Frontend dependency**: `DbConnectionsView.tsx` — the namespace label, the default port, the
first-use note, and the TLS checkbox disabled.
**Markers**: none.

## Test coverage

| Test | Source | Kind |
|---|---|---|
| `DbmlCommandsTests` (21) | `src/CodeFlow.App/Dbml/` | scenario — real temp directories and a real migrated database |
| `DbmlAssistantTests` (16) | `src/CodeFlow.App/Dbml/DbmlAssistant.cs` | seam — `ScriptedEngine` over the `AiRunner` delegate, no subprocess |
| `DbmlSnapshotBuilderTests` (17) | `src/CodeFlow.App/Dbml/DbmlSnapshotBuilder.cs` | pure — synthetic rows, so it covers all four engines' assembly |
| `SqliteIntrospectorTests` (13) | `src/CodeFlow.App/Dbml/Introspectors/SqliteIntrospector.cs` | scenario — a real SQLite file and real `PRAGMA` calls; the file-lock case only bites on Windows |
| `ServerIntrospectorTests` (4) | `Postgres`/`MySql`/`SqlServerIntrospector.cs` | integration — real servers, **skipped with the reason printed** unless `CORAFLOW_TEST_POSTGRES` / `_MYSQL` / `_SQLSERVER` are set; the class remarks carry the `docker run` lines. `_SQLSERVER=(localdb)\MSSQLLocalDB` runs it with Windows integrated authentication |
| `MigrationTests` (table and index counts) | `src/CodeFlow.App/Storage/Schema.cs` | scenario |
| `parse.test.ts` (8) | `frontend/src/lib/dbml/parse.ts` | boundary over `@dbml/core`, grammar included |
| `identifiers.test.ts` (3) | `frontend/src/lib/dbml/identifiers.ts` | pure — the key and the quoting rule |
| `editDbml.test.ts` (43) | `frontend/src/lib/dbml/editDbml.ts` | pure, and **every case that produces a document re-parses it** |
| `cardEdit.test.ts` (15) | `frontend/src/lib/dbml/cardEdit.ts` | pure — the rules the canvas and the view obey |
| `layout.test.ts` (14) | `frontend/src/lib/dbml/layout.ts` | pure — invariants, never pixels |
| `edges.test.ts` (2) | `frontend/src/lib/dbml/edges.ts` | pure |
| `routing.test.ts` (12) | `frontend/src/lib/dbml/routing.ts` | pure — shapes, lanes, markers |
| `inflect.test.ts` (56) | `frontend/src/lib/dbml/inflect.ts` | pure — case tables in both languages |
| `relationPhrase.test.ts` (8) | `frontend/src/lib/dbml/relationPhrase.ts` | pure — sentence choice and agreement |
| `exporters/sql.test.ts` (5) | `frontend/src/lib/dbml/exporters/sql.ts` | boundary over `@dbml/core` |
| `exporters/prisma.test.ts` (17) | `frontend/src/lib/dbml/exporters/prisma.ts` | pure — types, keys, both ends of every relation |
| `importers/sql.test.ts` (8) | `frontend/src/lib/dbml/importers/sql.ts` | boundary — every case re-parses the output |
| `importers/prisma.test.ts` (17) | `frontend/src/lib/dbml/importers/prisma.ts` | pure, plus the round trip against the exporter |
| `emitDbml.test.ts` (12) | `frontend/src/lib/dbml/emitDbml.ts` | pure — every case re-parses the output |
| `connectionError.test.ts` (4) | `frontend/src/lib/dbml/connectionError.ts` | pure — the sentinel |
| `assist.test.ts` (9) | `frontend/src/lib/dbml/assist.ts` | pure — the four proposal states and the table delta |
| `viewport.test.ts` (9) | `frontend/src/lib/canvas/viewport.ts` | pure — pan, zoom, fit, and where a floating panel goes |
| `documentPath.test.ts` (12) | `frontend/src/lib/documentPath.ts` | pure |
| `dbmlStore.test.ts` (18) | `frontend/src/state/dbmlStore.ts` | store, `lib/ipc/commands` mocked |
| `backend/irisodbc/kit_internal_test.go` | `backend/irisodbc/` | scenario — a served archive: digest refused, only two names taken, no second download, one download for four callers, unsupported platform |
| `backend/dbml/iris_internal_test.go` | `backend/dbml/engines_iris.go` | pure — the connection string, `;` refused, TLS refused, types, defaults, the IDKEY echo |
| `backend/dbml/iris_foreign_internal_test.go` | `backend/dbml/engines_iris_foreign.go` | pure — a foreign table's `PARAMETERS`, the remote name split, the server's keys placed on the IRIS tables (a column's case, a partial key dropped, a reference to a table not read dropped), the snapshot's `foreign`, the pass-through statements' quoting and casts. `CORAFLOW_PRINT_THROUGH=1` prints the statements to run by hand |
| `backend/dbml/iris_integration_test.go` (`TestIRISForeignTablesAgainstARealServer`) | `backend/dbml/engines_iris_foreign.go` | integration, read-only — an IRIS that already holds foreign tables, through the kit, named by `CORAFLOW_DB_IT_IRIS_FOREIGN=PORT/NAMESPACE/USER/SCHEMA`. Last run 2026-12-16: IRIS 2026.2 with a JDBC server to SQL Server 2022, 127 foreign tables, 127 with a key, 154 references |
| `backend/dbml/store_test.go`, `commands_test.go` (workspace) | `backend/dbml/store.go`, `commands.go` | scenario — a workspace lists only its own, a save with another workspace's id moves it, none or an unknown one is refused, `ForgetWorkspace` deletes only that workspace's passwords and rows, the list needs `workspaceId` |
| `backend/workspaces/workspaces_test.go` (`BeforeDeleteWorkspace`) | `backend/workspaces/commands.go` | seam — the hook runs before the delete, and a failing one keeps the workspace |
| `backend/storage/storage_test.go` (`…OldestWorkspace…`) | `backend/storage/migrations.go` | scenario — a connection from before stays null with no workspace and goes to the oldest on the next launch |
| `DbConnectionsView.test.tsx`, `DbConnectionPicker.test.tsx` | `frontend/src/components/dbconn/`, `dbml/` | component — the active workspace's list, moving, the dialog |
| `backend/dbml/iris_integration_test.go` | `backend/dbml/engines_iris.go` | integration — the real kit against IRIS, behind `CORAFLOW_DB_IT=1` and `CORAFLOW_DB_IT_IRIS_PORT`: composite keys and references in order, `CASCADE`, an identity, defaults, the IDKEY echo, a composite index |

The view itself is not tested: the renderer's Vitest runs `environment: "node"` with no jsdom and no
testing-library, so component behaviour is covered by extracting its logic — which is why
`documentPath.ts` is a module and not a function inside the modal.

## Markers raised

None yet.
