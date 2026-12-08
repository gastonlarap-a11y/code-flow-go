import {
  Code2,
  LayoutPanelLeft,
  Database,
  FileDiff,
  GitGraph,
  Home,
  Network,
  Send,
  ShieldCheck,
  SquareKanban,
  TableProperties,
  Workflow,
  type LucideIcon,
} from "lucide-react";
import type { TranslationKey } from "./i18n/translations";

/**
 * Every place the app can be, declared once.
 *
 * This replaces a closed union in `uiStore` plus four hand-maintained lists that had to agree with
 * it: `PROJECT_VIEWS`/`WORKSPACE_VIEWS` in `App.tsx`, `REPO_TABS`/`WORKSPACE_TABS` in the tab bar,
 * `VIEW_ORDER` in `shortcuts.ts`, and `VIEW_ITEMS` in the command palette. Adding a view meant
 * finding all five; missing one produced a view you could reach by shortcut but not see, or see but
 * not cycle to. Now the union is *derived* from this array, so a new entry is a new member of
 * `ModuleId` and every consumer either picks it up or stops compiling.
 *
 * Metadata only — no components. `App.tsx` keeps the id → element map because what it holds is a
 * deliberate code-splitting decision (Graph eager because it is the landing view, Monaco and the API
 * client lazy because they are not), and that decision does not belong in a table of labels. It also
 * keeps this file importable from `uiStore` and `shortcuts.ts` without dragging React through them.
 */
export interface AppModule {
  id: string;
  /** One meaning per glyph (UX-REDESIGN II.3): `GitBranch` is a branch, so Changes is a diff and
   *  the commit history is a graph; `Database` is a database, so the schema designer is a table. */
  icon: LucideIcon;
  labelKey: TranslationKey;
  /** The word in the module's tab above the view (`ModuleTabs`), one short word in either language
   *  — the full `labelKey` is the button's accessible name and its tooltip, and what the navigation
   *  column spells out for the modules it lists. */
  shortLabelKey: TranslationKey;
  /**
   * What the module follows. `repo` modules reload when a different project is selected; `workspace`
   * ones do not, which is why the API client's collections survive a repo switch. `app` follows
   * neither and is always reachable — Home is the landing page, so it has to render before there is
   * a workspace, let alone a repository. The distinction used to be an icon with a tooltip
   * (`ScopeMarker`); the navigation sidebar spells it out.
   *
   * **The headings it spells out do not reuse these names.** `workspace` reads "Tools" on screen,
   * because "workspace" is also the thing called Flow or achsdev — the box holding your repos,
   * collections and environments — and a heading that says "Workspace" over the API client claims
   * the two are related. They are not: this field is about what a module *follows*, and the
   * heading is about what it *is*.
   */
  scope: "repo" | "workspace" | "app";
  /**
   * The navigation heading the module is listed under — what it is *for*, where `scope` is what it
   * *follows*. The two used to be one field, and that is why the schema designer and the diagrams sat
   * under "Repository" beside the commit graph: true of their files, and no help finding them.
   *
   * - `code`: the repository's history and text — graph, changes, reviews, editor, work items.
   * - `design`: documents that describe the code — schema, diagrams, code map. Still `repo`-scoped:
   *   they are files in the folder and change with it, which is why the heading names the project.
   * - `tools`: what does not follow the selected repository — the API client (per workspace) and the
   *   database connections (per machine).
   *
   * Home has none: it is one entry, and a heading over a single row names nothing the row does not.
   */
  group?: NavGroup;
  /**
   * Registered, listed, and not built yet.
   *
   * Lets a module exist in the registry before its feature does, so shipping it is one entry here
   * rather than a hunt through five files, and the `Record<ModuleId, …>` maps in `App.tsx` and
   * `ContextPanel.tsx` already have a slot waiting for it. Such a module is **not offered**: not in
   * the navigation, not in the command bar, not in the cycling order. No entry sets it today — work
   * items, the module it was written for, has been built since.
   */
  comingSoon?: boolean;
  /**
   * Needs the selected project to be a git repository.
   *
   * A project is any folder the user picked — `create_project` validates nothing — so a plain
   * directory is a supported thing to open, and `graph` and `changes` have nothing to show in one.
   * They are *hidden* there rather than disabled: a disabled control says "this could work",
   * and for a folder with no history it never will. `editor` and `dbml` are deliberately unmarked;
   * they read files, not history.
   */
  requiresGit?: boolean;
}

/** The navigation's headings, in the order they are drawn. */
export const NAV_GROUPS = ["code", "design", "tools"] as const;
export type NavGroup = (typeof NAV_GROUPS)[number];

/**
 * Registry order is navigation order: grouped, then within a group as listed. `MODULE_ORDER` — the
 * next/previous-view cycle — is derived from it, so `Mod+Alt+←/→` walks Home, the open repository's
 * tabs left to right (Code, then Design), then the tools down the navigation column.
 * The numbered shortcuts are not: `Mod+0..5` are bound by id in `shortcuts.ts`, so reordering here
 * moves none of them. A test holds the array to that shape.
 */
export const APP_MODULES = [
  { id: "home", icon: Home, labelKey: "home.title", shortLabelKey: "home.title", scope: "app" },
  {
    id: "graph",
    icon: GitGraph,
    labelKey: "nav.module.graph",
    shortLabelKey: "nav.module.graph",
    scope: "repo",
    group: "code",
    requiresGit: true,
  },
  {
    id: "changes",
    icon: FileDiff,
    labelKey: "nav.module.changes",
    shortLabelKey: "nav.module.changes",
    scope: "repo",
    group: "code",
    requiresGit: true,
  },
  // Beside Changes because a review is of changes — a pull request's or the working tree's — and
  // `requiresGit` for the same reason: a folder with no history has neither.
  {
    id: "review",
    icon: ShieldCheck,
    labelKey: "nav.module.review",
    shortLabelKey: "nav.short.review",
    scope: "repo",
    group: "code",
    requiresGit: true,
  },
  { id: "editor", icon: Code2, labelKey: "nav.module.editor", shortLabelKey: "nav.module.editor", scope: "repo", group: "code" },
  {
    id: "workitems",
    icon: SquareKanban,
    labelKey: "nav.module.workitems",
    shortLabelKey: "nav.short.workitems",
    scope: "repo",
    group: "code",
  },
  // No `requiresGit`: a schema document is a file in the folder, and reading one needs no history.
  { id: "dbml", icon: TableProperties, labelKey: "nav.module.dbml", shortLabelKey: "nav.module.dbml", scope: "repo", group: "design" },
  // Diagrams are files in the folder too, for the same reason and with the same consequence: they
  // are versioned beside the code they describe.
  {
    id: "diagram",
    icon: Workflow,
    labelKey: "nav.module.diagram",
    shortLabelKey: "nav.module.diagram",
    scope: "repo",
    group: "design",
  },
  // The code map reads the folder's code, not its history: a plain directory maps as well as a
  // repository does (18-code-map.md).
  { id: "codemap", icon: Network, labelKey: "nav.module.codemap", shortLabelKey: "nav.short.codemap", scope: "repo", group: "design" },
  // `app`: its consoles span every project and workspace, and the point of the view is to see all of
  // them at once (22-agent-terminals.md).
  { id: "agents", icon: LayoutPanelLeft, labelKey: "nav.module.agents", shortLabelKey: "nav.short.agents", scope: "app", group: "tools" },
  { id: "api", icon: Send, labelKey: "nav.module.api", shortLabelKey: "nav.module.api", scope: "workspace", group: "tools" },
  // `app`, not `workspace`: a connection is a thing on this machine, read from whichever folder is
  // open (03-storage.md, `db_connections`), so it needs neither a project nor a workspace.
  {
    id: "dbconnections",
    icon: Database,
    labelKey: "nav.module.dbconnections",
    shortLabelKey: "nav.short.dbconnections",
    scope: "app",
    group: "tools",
  },
] as const satisfies readonly AppModule[];

/**
 * One entry of the registry, with its literal id intact.
 *
 * `AppModule` is the shape an entry must satisfy; this is what an entry actually *is*. Consumers
 * want the second one — indexing a `Record<ModuleId, …>` with an `AppModule["id"]` is indexing it
 * with `string`, which does not compile, and that is the check worth keeping.
 */
export type RegisteredModule = (typeof APP_MODULES)[number];

/** The id of any registered module. Derived, so it cannot drift from the array above. */
export type ModuleId = RegisteredModule["id"];

const BY_ID = new Map<string, RegisteredModule>(APP_MODULES.map((m) => [m.id, m]));

export function moduleById(id: ModuleId): RegisteredModule {
  // Every `ModuleId` comes from `APP_MODULES`, so the lookup cannot miss.
  return BY_ID.get(id)!;
}

/**
 * Whether a string names a registered module.
 *
 * The persisted-navigation path needs this: a stored id from an older version can name a module that
 * no longer exists, and landing on it would leave the app showing nothing.
 */
export function isModuleId(id: string): id is ModuleId {
  return BY_ID.has(id);
}

export function modulesInScope(scope: AppModule["scope"]): readonly RegisteredModule[] {
  return APP_MODULES.filter((m) => m.scope === scope);
}

/** The modules you can actually get to. Registered-but-unbuilt ones are listed in the navigation
 * and nowhere that navigates. */
export const REACHABLE_MODULES: readonly RegisteredModule[] = APP_MODULES.filter(
  // `in` rather than a plain read: `as const` gives the entries that omit the flag no such property
  // at all, so the field only exists on the ones that set it.
  (m) => !("comingSoon" in m && m.comingSoon),
);

/** Cycling order for the next/previous-view shortcuts: registry order, minus what is not built. */
export const MODULE_ORDER: readonly ModuleId[] = REACHABLE_MODULES.map((m) => m.id);

/**
 * The modules a project in this state can actually open.
 *
 * `isGitRepo === null` means "not resolved yet" and keeps everything listed: the answer arrives one
 * IPC round-trip after the project is selected, and hiding two entries for that moment reads as the
 * navigation flickering.
 */
export function availableModules(isGitRepo: boolean | null): readonly RegisteredModule[] {
  if (isGitRepo !== false) return REACHABLE_MODULES;
  // `in` rather than a plain read, for the same reason as `REACHABLE_MODULES`: `as const` leaves
  // the property off the entries that omit it.
  return REACHABLE_MODULES.filter((m) => !("requiresGit" in m && m.requiresGit));
}

/** The group a module is listed under, or null for the ungrouped entry at the top (Home). */
export function groupOf(module: RegisteredModule): NavGroup | null {
  // `in` rather than a plain read, for the same reason as `REACHABLE_MODULES`.
  return "group" in module ? module.group : null;
}

/** What the navigation lists under one heading, given what the selected project turned out to be. */
export function availableInGroup(group: NavGroup | null, isGitRepo: boolean | null): readonly RegisteredModule[] {
  return availableModules(isGitRepo).filter((m) => groupOf(m) === group);
}
