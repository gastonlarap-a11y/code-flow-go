import assert from "node:assert/strict";
import { fileURLToPath } from "node:url";
import { test } from "vitest";
import { componentFiles, handPickedHovers, nativeTitles, pixelTextSizes, readSource } from "./ui-conventions.mjs";

/**
 * The design-system rules that can be checked without a DOM, checked.
 *
 * No `text-[Npx]` outside the type scale; an icon-only control is an `IconButton` (whose label feeds
 * a real tooltip, not a native `title`); and a hover wash comes from the overlay scale
 * (`hover:bg-overlay-hover`), not a per-component `bg-black/[0.0N]`. The UX redesign migrated the app
 * onto them one area at a time rather than by find-and-replace. A rule enforced only by review is a
 * rule that comes back: this makes a migrated file stay migrated, and CI is where that is noticed.
 *
 * The type-scale and title rules have **no exemption list any more** — each phase deleted its own
 * entries and phase D deleted the last. The hover rule is newer and still has its backlog; the
 * title rule keeps one allowlist entry, which is not a backlog — see below.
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
 * The hover wash's backlog — and unlike `NATIVE_TITLE_ALLOWED`, a backlog, the shape the type scale's
 * exemption list had until phase D emptied it.
 *
 * `hover:bg-overlay-hover` arrived with the information-architecture pass (UX-REDESIGN Part IV),
 * which migrated the files it touched and no others: the redesign moves an area at a time, never by
 * find-and-replace (§II.2). Every other file still carrying a `hover:bg-black/[0.0N]` pair is listed
 * here. A PR that migrates one deletes its entry; nothing may be added.
 */
const HAND_PICKED_HOVER_BACKLOG = new Set([
  "ai/ActivityModal.tsx",
  "ai/ActivityPanel.tsx",
  "ai/ChatModelPicker.tsx",
  "ai/FindingCard.tsx",
  "ai/LinkSessionsSection.tsx",
  "ai/PrCommentCard.tsx",
  "api/EnvironmentModal.tsx",
  "api/GraphqlPanel.tsx",
  "api/HistoryList.tsx",
  "api/KeyValueTable.tsx",
  "api/ResponsePanel.tsx",
  "api/RunnerModal.tsx",
  "api/stream/shared.tsx",
  "common/ProviderTabs.tsx",
  "editor/AnchorsPanel.tsx",
  "editor/CodeSnapModal.tsx",
  "editor/DebugPanel.tsx",
  "editor/SearchPanel.tsx",
  "git/ChangesPanel.tsx",
  "git/GraphView.tsx",
  "home/HomeView.tsx",
  "layout/CommitDiffModal.tsx",
  "layout/HeaderContext.tsx",
  "layout/WorkspaceMenu.tsx",
  "layout/sidebar/GitSection.tsx",
  "layout/sidebar/ProjectRow.tsx",
  "layout/sidebar/PullRequestsSection.tsx",
  "settings/ProvidersSection.tsx",
  "settings/ReviewContextEditor.tsx",
  "settings/ShortcutsSettings.tsx",
  "settings/SkillsSettings.tsx",
  "settings/ThemeSettings.tsx",
  "terminal/TerminalDock.tsx",
]);

test("no component picks its own hover wash", () => {
  const offenders = [];
  for (const file of files) {
    if (HAND_PICKED_HOVER_BACKLOG.has(file)) continue;
    for (const hit of handPickedHovers(readSource(ROOT, file))) offenders.push(`${file}:${hit.line} ${hit.value}`);
  }
  assert.deepEqual(offenders, [], "use hover:bg-overlay-hover (index.css):\n" + offenders.join("\n"));
});

/** A backlog entry whose file is clean is a migration that forgot to say so. */
test("the hover backlog lists only files that still need it", () => {
  const done = [...HAND_PICKED_HOVER_BACKLOG].filter(
    (file) => !files.includes(file) || handPickedHovers(readSource(ROOT, file)).length === 0,
  );
  assert.deepEqual(done, [], `migrated or gone — delete from the backlog: ${done.join(", ")}`);
});

/** An allowlist naming a file that no longer exists is an exception nobody is taking any more. */
test("the allowlist names files that exist", () => {
  const present = new Set(files);
  const stale = [...NATIVE_TITLE_ALLOWED].filter((f) => !present.has(f));
  assert.deepEqual(stale, [], `allowed files that no longer exist: ${stale.join(", ")}`);
});
