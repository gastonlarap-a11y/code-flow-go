import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { test } from "vitest";
import {
  componentFiles,
  handDrawnFields,
  handPickedHovers,
  nativeTitles,
  overlaysAsColour,
  pixelTextSizes,
  readSource,
  stringConstants,
} from "./ui-conventions.mjs";

/**
 * The design-system rules that can be checked without a DOM, checked.
 *
 * No `text-[Npx]` outside the type scale; an icon-only control is an `IconButton` (whose label feeds
 * a real tooltip, not a native `title`); and a hover wash comes from the overlay scale
 * (`hover:bg-overlay-hover`), not a per-component `bg-black/[0.0N]`. The UX redesign migrated the app
 * onto them one area at a time rather than by find-and-replace. A rule enforced only by review is a
 * rule that comes back: this makes a migrated file stay migrated, and CI is where that is noticed.
 *
 * **There is no backlog any more.** Each phase deleted its own entries: phase D emptied the type
 * scale's, and the change after 3.11 emptied the hover wash's. The title rule keeps one allowlist
 * entry, which is not a backlog — see below.
 *
 * This lives in `scripts/` and reads the files as text, like `i18n-parity` and `density-css` do:
 * `node:fs` has no place in `src/`, which is compiled without Node types on purpose.
 */

const ROOT = fileURLToPath(new URL("../src/components", import.meta.url));

/**
 * The one place a native `title` is correct, and it is not a migration that never happened.
 *
 * `layout/WindowControls.tsx`'s three Windows caption buttons imitate the OS's own chrome, down to
 * keeping the OS's own tooltip; the app's bubble is an app affordance and these three are the
 * window's. The i18n'd `aria-label` beside each one is what accessibility depends on, and the file
 * says so.
 *
 * It named `layout/TitleBar.tsx` until the 2.0 command header replaced that file. The buttons moved
 * out into their own module rather than into the new header: the exemption is about the window's
 * chrome specifically, and keeping it that narrow is what stops it becoming a general licence for
 * whichever component happens to hold them.
 *
 * A second entry here needs the same standard: a reason written in the file it names.
 */
const NATIVE_TITLE_ALLOWED = new Set(["layout/WindowControls.tsx"]);

const files = componentFiles(ROOT);

test("no component picks its own text size outside the scale", () => {
  const offenders = [];
  for (const file of files) {
    const hits = pixelTextSizes(readSource(ROOT, file));
    for (const hit of hits) offenders.push(`${file}:${hit.line} ${hit.value}`);
  }
  assert.deepEqual(
    offenders,
    [],
    "use the type scale (text-badge / text-ui / text-body / text-relaxed / text-title):\n" +
      offenders.join("\n"),
  );
});

test("no control is labelled with a native title attribute", () => {
  const offenders = [];
  for (const file of files) {
    if (NATIVE_TITLE_ALLOWED.has(file)) continue;
    const hits = nativeTitles(readSource(ROOT, file));
    for (const hit of hits) offenders.push(`${file}:${hit.line} <${hit.tag} title=…>`);
  }
  assert.deepEqual(
    offenders,
    [],
    "use Tooltip, or IconButton's required label, instead of the native title:\n" +
      offenders.join("\n"),
  );
});

/**
 * The hover wash. It had drifted to five black/white pairs (0.02/0.03 up to 0.05/0.08) across 39
 * files; 3.11 introduced `hover:bg-overlay-hover` with a backlog of the 33 files it had not reached,
 * and the next change emptied it. Like the type scale, it now holds everywhere with no exceptions.
 *
 * `layout/WindowControls.tsx`'s `hover:bg-black/10` is not this pattern and is left alone on
 * purpose: those are the Windows caption buttons, which imitate the OS's own chrome (see
 * `NATIVE_TITLE_ALLOWED` above for the same reasoning).
 */
test("no component picks its own hover wash", () => {
  const offenders = [];
  for (const file of files) {
    for (const hit of handPickedHovers(readSource(ROOT, file))) offenders.push(`${file}:${hit.line} ${hit.value}`);
  }
  assert.deepEqual(offenders, [], "use hover:bg-overlay-hover (index.css):\n" + offenders.join("\n"));
});

/**
 * An overlay step is an opacity, not a colour: the TaskBoard's columns were set to
 * `bg-[var(--cf-overlay-hover)]`, which is `background-color: 0.05` and painted nothing.
 */
test("no component paints with an overlay step as if it were a colour", () => {
  const offenders = [];
  for (const file of files) {
    for (const hit of overlaysAsColour(readSource(ROOT, file))) offenders.push(`${file}:${hit.line} ${hit.value}`);
  }
  assert.deepEqual(offenders, [], "use bg-overlay-hover (index.css):\n" + offenders.join("\n"));
});

/**
 * The files that still draw a text field by hand, as W5 left them: a backlog, unlike the title
 * rule's entry. W5 put the 70 fields that shared a box constant (`FIELD`, `FIELD_INPUT`, `INPUT`) on
 * `TextField` / `TextArea` with no visible change; these 73 fields each spell a box of their own, and
 * moving one means measuring its look first (dev-harness, `adopt-ui-kit.md`). The list only shrinks:
 * a new file may not draw a field, and a file that stops drawing one must leave the list.
 */
const HAND_DRAWN_FIELD_BACKLOG = new Set([
  "agents/AgentPane.tsx",
  "agents/LineCommentNote.tsx",
  "ai/ActivityModal.tsx",
  "ai/ThreadReply.tsx",
  "api/ApiModal.tsx",
  "api/ApiSidebar.tsx",
  "api/CollectionTreeRows.tsx",
  "api/EnvironmentModal.tsx",
  "api/GraphqlPanel.tsx",
  "api/ImportModal.tsx",
  "api/KeyValueTable.tsx",
  "api/RequestBuilder.tsx",
  "api/RequestSettingsPanel.tsx",
  "api/VariableInput.tsx",
  "api/stream/MqttPanel.tsx",
  "api/stream/WebSocketPanel.tsx",
  "api/stream/shared.tsx",
  "codemap/AskPanel.tsx",
  "codemap/SymbolsView.tsx",
  "codemap/map/MapView.tsx",
  "dbml/DbmlAiModal.tsx",
  "dbml/ImportDbmlModal.tsx",
  "dbml/NewDbmlModal.tsx",
  "dbml/TableCardParts.tsx",
  "diagram/AiDiagramDialog.tsx",
  "diagram/ArchifyRefineDialog.tsx",
  "diagram/ClassDiagramDialog.tsx",
  "diagram/DestinationField.tsx",
  "diagram/DiagramInspector.tsx",
  "diagram/DiagramPalette.tsx",
  "diagram/NewDiagramModal.tsx",
  "editor/DebugPanel.tsx",
  "editor/FileTree.tsx",
  "editor/SearchPanel.tsx",
  "git/ChangesPanel.tsx",
  "git/ConflictsBanner.tsx",
  "layout/CloneRepoModal.tsx",
  "layout/ConnectGithubModal.tsx",
  "layout/CreatePrModal.tsx",
  "layout/OpenPrLinkModal.tsx",
  "layout/WorkspaceMenu.tsx",
  "layout/sidebar/GitSection.tsx",
  "settings/ContextFoldersSettings.tsx",
  "settings/FolderContextSource.tsx",
  "settings/GitSettings.tsx",
  "settings/McpSettings.tsx",
  "settings/ProjectsSettings.tsx",
  "settings/PromptTemplates.tsx",
  "settings/ReviewContextEditor.tsx",
  "settings/SddSettings.tsx",
  "settings/SkillsSettings.tsx",
  "settings/WorkspacePromptEditor.tsx",
  "terminal/TerminalDock.tsx",
]);

/** Every string constant under `components/`, so a box imported from a sibling is still seen. */
const sharedConstants = new Map(
  componentFiles(ROOT, [".ts", ".tsx"]).flatMap((file) => [...stringConstants(readSource(ROOT, file))]),
);

/** The files that draw a field by hand, with where. `common/` is where the fields themselves live. */
function handDrawnByFile() {
  const out = new Map();
  for (const file of files) {
    if (file.startsWith("common/")) continue;
    const hits = handDrawnFields(readSource(ROOT, file), sharedConstants);
    if (hits.length > 0) out.set(file, hits);
  }
  return out;
}

test("no new component draws a text field's box by hand", () => {
  const offenders = [];
  for (const [file, hits] of handDrawnByFile()) {
    if (HAND_DRAWN_FIELD_BACKLOG.has(file)) continue;
    for (const hit of hits) offenders.push(`${file}:${hit.line} <${hit.tag} className="… border …">`);
  }
  assert.deepEqual(
    offenders,
    [],
    "use TextField or TextArea with a look (components/common, lib/ui/kitControls.ts):\n" + offenders.join("\n"),
  );
});

test("the hand-drawn field backlog names only files that still draw one", () => {
  const drawing = handDrawnByFile();
  const done = [...HAND_DRAWN_FIELD_BACKLOG].filter((f) => !drawing.has(f));
  assert.deepEqual(done, [], `no hand-drawn field left; take these off HAND_DRAWN_FIELD_BACKLOG: ${done.join(", ")}`);
});

test("the detector sees a box written on the tag, in a constant, or in a sibling's constant", () => {
  assert.equal(handDrawnFields('<input className="w-full border px-2" />').length, 1);
  assert.equal(handDrawnFields('const BOX = "w-full " + "border";\n<textarea className={`${BOX} resize-y`} />').length, 1);
  assert.equal(handDrawnFields("<input className={INPUT} />", new Map([["INPUT", "rounded border"]])).length, 1);
  // Not a box: a checkbox, an underline, a border colour alone, a component, an arrow in a handler.
  assert.equal(handDrawnFields('<input type="checkbox" className="border" />').length, 0);
  assert.equal(handDrawnFields('<input className="border-b bg-transparent" />').length, 0);
  assert.equal(handDrawnFields('<input className="border-[var(--cf-border)]" />').length, 0);
  assert.equal(handDrawnFields('<TextField look="dialog" className="border" />').length, 0);
  assert.equal(handDrawnFields('<input onChange={(e) => set(e)} placeholder=\'{"a":1}\' />\n<div className="border" />').length, 0);
});

/** An allowlist naming a file that no longer exists is an exception nobody is taking any more. */
test("the allowlist names files that exist", () => {
  const present = new Set(files);
  const stale = [...NATIVE_TITLE_ALLOWED, ...HAND_DRAWN_FIELD_BACKLOG].filter((f) => !present.has(f));
  assert.deepEqual(stale, [], `allowed files that no longer exist: ${stale.join(", ")}`);
});
