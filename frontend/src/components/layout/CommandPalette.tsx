import { useEffect, useMemo, useState } from "react";
import { PickerModal, PickerGroupLabel } from "../common/PickerModal";
import {
  Briefcase,
  Cloud,
  Cog,
  Download,
  FolderGit2,
  FolderPlus,
  GitBranch,
  Link2,
  MessageCircle,
  Plus,
  TerminalSquare,
} from "lucide-react";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useRepoStore } from "../../state/repoStore";
import { useUiStore, type PaletteScope } from "../../state/uiStore";
import { useTerminalStore } from "../../state/terminalStore";
import { ensureApiStoreLoaded } from "../../state/apiStore";
import { useApiTabsStore } from "../../state/apiTabsStore";
import { useApiTreeStore } from "../../state/apiTreeStore";
import { useApiModalStore } from "../../state/apiModalStore";
import { useT } from "../../state/languageStore";
import { listRepoFiles } from "../../lib/ipc/commands";
import { FileTypeIcon } from "../common/FileTypeIcon";
import { REACHABLE_MODULES } from "../../lib/modules";
import { SETTINGS_SECTIONS } from "../../lib/settingsSections";
import { SCOPE_PREFIXES, parseQuery, queryForScope } from "../../lib/ui/commandScope";
import { useListNavigation } from "../../lib/ui/useListNavigation";
import { bindingFor, useShortcutsStore } from "../../state/shortcutsStore";
import { SHORTCUT_COMMANDS, type ShortcutId } from "../../lib/shortcuts";
import { chordKeycaps } from "../../lib/keys";
import { Keycap } from "./ShortcutsModal";
import { rankByFuzzy } from "../../lib/ui/fuzzyScore";
import type { TranslationKey } from "../../lib/i18n/translations";
import type { Project } from "../../types/domain";

type PaletteGroup =
  | "workspaces"
  | "projects"
  | "branches"
  | "files"
  | "views"
  | "actions"
  | "api"
  | "settings";

interface PaletteItem {
  key: string;
  /** A lucide icon, or — for a file row — the file's path, drawn with the file's own icon. */
  icon: typeof GitBranch | { filePath: string };
  label: string;
  /** Shown after the label, dimmed — the directory of a file, and nothing else so far. */
  detail?: string;
  /**
   * Tints the icon. Set for a workspace and a repository, whose colour the user chose; left unset
   * for everything else, which keeps the muted token this list is built on.
   */
  tint?: string;
  /** The shortcut that does the same thing, shown at the row's end so the palette teaches it. */
  shortcut?: ShortcutId;
  group: PaletteGroup;
  onSelect: () => void;
}

/**
 * What each scope lists.
 *
 * A scope arrives two ways: from a shortcut ("switch repository" wants repositories, not everything
 * the app can do) or from a prefix typed into the command bar. `commands` is the `>` scope — the
 * things the app can *do*, as opposed to the places it can go — and `files`/`branches` are what used
 * to be two separate modals.
 */
const SCOPE_GROUPS: Record<PaletteScope, PaletteGroup[]> = {
  all: ["workspaces", "projects", "branches", "views", "actions", "api", "settings"],
  workspaces: ["workspaces"],
  projects: ["projects"],
  branches: ["branches"],
  files: ["files"],
  commands: ["views", "actions", "api", "settings"],
};

/**
 * Straight off the registry, rather than a fifth hand-kept copy of it.
 *
 * This list was the one `lib/modules.ts` was supposed to absorb and did not, and it had already
 * drifted: it named the API client with `api.title` and a `Zap` where the registry says
 * `nav.module.api` and `Send`, so the same module answered to two labels and two icons depending on
 * how you reached it. Deriving it means a new module is listed here the moment it is registered —
 * except the ones registered precisely because they do not exist yet, which would be a command
 * that takes you to an empty screen.
 */
const VIEW_ITEMS = REACHABLE_MODULES;

/** Straight off `lib/settingsSections.ts`, for the reason `VIEW_ITEMS` reads the module registry:
 * the hand-kept copy that was here had drifted out of the nav's order and had no Requirements. */
const SETTINGS_ITEMS = SETTINGS_SECTIONS;

const GROUP_LABEL_KEY: Record<PaletteGroup, TranslationKey> = {
  workspaces: "sidebar.workspaces",
  projects: "sidebar.projects",
  branches: "sidebar.localBranches",
  files: "commandbar.files",
  views: "titlebar.goTo",
  actions: "titlebar.aiActions",
  api: "api.title",
  settings: "statusbar.settings",
};

/** The scopes a prefix reaches, named for their chip. */
const SCOPE_LABEL_KEY: Record<PaletteScope, TranslationKey> = {
  all: "commandbar.scopeAll",
  commands: "commandbar.scopeCommands",
  files: "commandbar.files",
  branches: "commandbar.scopeBranches",
  workspaces: "sidebar.workspaces",
  projects: "sidebar.projects",
};

/** How many rows "Recent" lists. */
const RECENT_ROWS = 5;

/** A view's own shortcut (`view.graph` → `Mod+1`), when it has one. Spread into the row, because
 * `exactOptionalPropertyTypes` refuses `shortcut: undefined`. */
function viewShortcut(id: string): { shortcut?: ShortcutId } {
  const command = SHORTCUT_COMMANDS.find((c) => c.id === `view.${id}`);
  return command ? { shortcut: command.id } : {};
}

/** How many file rows are drawn. Matching runs over the whole repo; nobody scrolls a thousand
 * results, they type two more letters. */
const MAX_FILE_ROWS = 40;

const NO_PROJECTS: readonly Project[] = [];

export function CommandPalette({
  scope: initialScope = "all",
  initialQuery = "",
  onClose,
}: {
  scope?: PaletteScope;
  initialQuery?: string;
  onClose: () => void;
}) {
  const t = useT();
  // The field starts pre-scoped when a shortcut named one, so the prefix is visible and the user can
  // widen the search by deleting it — a scope you cannot see is a scope you cannot leave.
  const [query, setQuery] = useState(() => queryForScope(initialScope, initialQuery));

  const workspaces = useWorkspaceStore((s) => s.workspaces);
  const setActiveWorkspace = useWorkspaceStore((s) => s.setActiveWorkspace);
  const activeWorkspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  // Selecting the raw (stably-referenced) map and only applying the `?? []` fallback in the
  // render body — not inside the selector — avoids handing useSyncExternalStore a brand-new
  // array on every store update, which previously caused a real infinite-render loop elsewhere
  // in this app (see prStore's EMPTY_PRS fix).
  const projectsByWorkspace = useWorkspaceStore((s) => s.projectsByWorkspace);
  // The fallback is a module constant, not a fresh `[]`: a new array each render would make the
  // item list below rebuild on every keystroke whenever no workspace is open.
  const projects = (activeWorkspaceId ? projectsByWorkspace[activeWorkspaceId] : undefined) ?? NO_PROJECTS;
  const setActiveProject = useWorkspaceStore((s) => s.setActiveProject);
  const branches = useRepoStore((s) => s.branches);
  const checkoutBranch = useRepoStore((s) => s.checkoutBranch);
  const checkoutRemoteBranch = useRepoStore((s) => s.checkoutRemoteBranch);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const openSettings = useUiStore((s) => s.openSettings);
  const openApiModal = useApiModalStore((s) => s.openApiModal);
  const openPrLinkModal = useUiStore((s) => s.openPrLinkModal);
  const openInEditor = useUiStore((s) => s.openInEditor);
  const toggleAiPanel = useUiStore((s) => s.toggleAiPanel);
  const toggleTerminalPanel = useTerminalStore((s) => s.togglePanel);
  const activeProject = useWorkspaceStore((s) => s.activeProject());

  // The scope the field is asking for, which is either what a shortcut opened with or what the
  // prefix says. Deriving it from the text rather than tracking it separately is what lets deleting
  // the prefix widen the search back out.
  const { scope, term } = parseQuery(query);

  // Repo files, fetched only once the `@` scope is actually entered — a walk of the whole working
  // tree is not worth paying for on every palette opening, and most openings are not about files.
  // Re-read per entry rather than cached: files appear and vanish between openings, and one walk is
  // fast enough that a stale list is the worse trade.
  const [files, setFiles] = useState<string[] | null>(null);
  const repoPath = activeProject?.local_path ?? null;
  const wantsFiles = scope === "files";

  useEffect(() => {
    if (!wantsFiles || !repoPath) return;
    let cancelled = false;
    void listRepoFiles(repoPath)
      .then((result) => {
        if (!cancelled) setFiles(result);
      })
      .catch(() => {
        if (!cancelled) setFiles([]);
      });
    return () => {
      cancelled = true;
    };
  }, [wantsFiles, repoPath]);

  const items = useMemo<PaletteItem[]>(() => {
    const workspaceItems: PaletteItem[] = workspaces.map((w) => ({
      key: `workspace:${w.id}`,
      icon: Briefcase,
      label: w.name,
      tint: w.color,
      group: "workspaces",
      onSelect: () => setActiveWorkspace(w.id),
    }));

    const projectItems: PaletteItem[] = projects.map((p) => ({
      key: `project:${p.id}`,
      icon: FolderGit2,
      label: p.name,
      tint: p.color,
      group: "projects",
      onSelect: () => setActiveProject(p.id),
    }));

    const branchItems: PaletteItem[] = branches.map((b) => ({
      key: `branch:${b.name}`,
      icon: b.is_remote ? Cloud : GitBranch,
      label: b.name,
      group: "branches",
      onSelect: () => (b.is_remote ? checkoutRemoteBranch(b.name) : checkoutBranch(b.name)),
    }));

    const viewItems: PaletteItem[] = [
      ...VIEW_ITEMS.map(({ id, labelKey, icon }) => ({
        key: `view:${id}`,
        icon,
        label: t(labelKey),
        ...viewShortcut(id),
        group: "views" as const,
        onSelect: () => setActiveView(id),
      })),
      {
        key: "view:ai-panel",
        icon: MessageCircle,
        label: t("chat.title"),
        shortcut: "panel.ai",
        group: "views" as const,
        onSelect: () => toggleAiPanel(),
      },
      {
        key: "view:terminal",
        icon: TerminalSquare,
        label: t("tabbar.terminal"),
        shortcut: "panel.terminal",
        group: "views" as const,
        onSelect: () => toggleTerminalPanel(),
      },
    ];

    // Reviewing a PR from its link needs nothing but the link — no project open, no repo picked.
    const actionItems: PaletteItem[] = [
      {
        key: "action:pr-from-link",
        icon: Link2,
        label: t("prLink.menuItem"),
        shortcut: "pr.fromLink",
        group: "actions",
        onSelect: () => openPrLinkModal(),
      },
    ];

    // The API client is app-global, so these work with no project open — but each one has to
    // switch to the view as well, because `ApiView` is what mounts the tab strip and the modals.
    const openApi = (then?: () => void) => {
      setActiveView("api");
      void ensureApiStoreLoaded().then(() => then?.());
    };

    const apiItems: PaletteItem[] = [
      {
        key: "api:new-request",
        icon: Plus,
        label: t("api.newRequest"),
        group: "api",
        onSelect: () => openApi(() => useApiTabsStore.getState().openScratchTab()),
      },
      {
        key: "api:new-collection",
        icon: FolderPlus,
        label: t("api.newCollection"),
        group: "api",
        onSelect: () =>
          openApi(() => void useApiTreeStore.getState().createCollection(t("api.untitledCollection"))),
      },
      {
        key: "api:import",
        icon: Download,
        label: t("api.import.title"),
        group: "api",
        onSelect: () => openApi(() => openApiModal({ kind: "import" })),
      },
    ];

    const settingsItems: PaletteItem[] = SETTINGS_ITEMS.map(({ id, labelKey }) => ({
      key: `settings:${id}`,
      icon: Cog,
      label: t(labelKey),
      group: "settings",
      onSelect: () => openSettings(id),
    }));

    return [
      ...workspaceItems,
      ...projectItems,
      ...branchItems,
      ...viewItems,
      ...actionItems,
      ...apiItems,
      ...settingsItems,
    ];
  }, [
    workspaces,
    projects,
    branches,
    t,
    setActiveWorkspace,
    setActiveProject,
    checkoutBranch,
    checkoutRemoteBranch,
    setActiveView,
    openSettings,
    openApiModal,
    openPrLinkModal,
    toggleAiPanel,
    toggleTerminalPanel,
  ]);

  const groups = SCOPE_GROUPS[scope];

  /**
   * File rows, ranked the way quick-open ranks them.
   *
   * Substring matching is right for the other groups — a workspace called "Work" should not surface
   * for "wrk" — but paths are long and typed in fragments, so files get `fuzzyScore` instead. That
   * asymmetry is deliberate and is why this is a separate list rather than more `items`.
   */
  const fileItems = useMemo<PaletteItem[]>(() => {
    if (!wantsFiles || !files) return [];
    return rankByFuzzy(files, term, (path) => path, MAX_FILE_ROWS).map((path) => {
      const name = path.slice(path.lastIndexOf("/") + 1);
      return {
        key: `file:${path}`,
        icon: { filePath: path },
        label: name,
        detail: path.slice(0, Math.max(0, path.length - name.length - 1)),
        group: "files" as const,
        onSelect: () => openInEditor(path),
      };
    });
  }, [wantsFiles, files, term, openInEditor]);

  const filtered = useMemo(() => {
    const q = term.trim().toLowerCase();
    const inScope = items.filter((item) => groups.includes(item.group));
    const matched = q ? inScope.filter((item) => item.label.toLowerCase().includes(q)) : inScope;
    return [...matched, ...fileItems];
  }, [items, groups, term, fileItems]);

  // An empty field opens on what was just used. Those rows leave their own group while they are
  // listed here, so the arrows never pass the same row twice.
  const recentKeys = useUiStore((s) => s.paletteRecent);
  const rememberPaletteItem = useUiStore((s) => s.rememberPaletteItem);
  const sections = useMemo(() => {
    const byKey = new Map(filtered.map((item) => [item.key, item]));
    const recent =
      scope === "all" && term.trim() === ""
        ? recentKeys.flatMap((key) => byKey.get(key) ?? []).slice(0, RECENT_ROWS)
        : [];
    const listed = new Set(recent.map((item) => item.key));
    const out: { id: PaletteGroup | "recent"; items: PaletteItem[] }[] = [];
    if (recent.length > 0) out.push({ id: "recent", items: recent });
    for (const group of groups) {
      const groupItems = filtered.filter((item) => item.group === group && !listed.has(item.key));
      if (groupItems.length > 0) out.push({ id: group, items: groupItems });
    }
    return out;
  }, [filtered, groups, scope, term, recentKeys]);
  const rows = useMemo(() => sections.flatMap((section) => section.items), [sections]);

  const choose = (item: PaletteItem) => {
    rememberPaletteItem(item.key);
    item.onSelect();
    onClose();
  };

  const { active, setActive, reset, listRef, onKeyDown } = useListNavigation(rows.length, (index) => {
    const item = rows[index];
    if (item) choose(item);
  });

  // A new query is a new list: the highlight goes back to its best match.
  const changeQuery = (next: string) => {
    setQuery(next);
    reset();
  };

  // The binding in force, so a shortcut rebound in Settings shows its new keys here at once.
  const overrides = useShortcutsStore((s) => s.overrides);

  // The scopes a prefix reaches, as chips: the one in force is marked, and a click swaps the prefix
  // and keeps what was typed after it. A scope only a shortcut opens (workspaces, projects) has no
  // prefix to type, so it gets a chip only while it is the one in force.
  const chips: { scope: PaletteScope; prefix: string | null; label: string }[] = [
    { scope: "all", prefix: null, label: t("commandbar.scopeAll") },
    ...SCOPE_PREFIXES.map(({ prefix, scope: chipScope }) => ({
      scope: chipScope,
      prefix,
      label: t(SCOPE_LABEL_KEY[chipScope]),
    })),
  ];
  if (!chips.some((chip) => chip.scope === scope)) {
    chips.push({ scope, prefix: null, label: t(GROUP_LABEL_KEY[groups[0]!]) });
  }

  let rowIndex = -1;

  return (
    <PickerModal
      placeholder={scope === "all" ? t("commandbar.placeholder") : t(GROUP_LABEL_KEY[groups[0]!])}
      value={query}
      onValueChange={changeQuery}
      size="lg"
      listRef={listRef}
      onKeyDown={onKeyDown}
      onClose={onClose}
      header={
        <div role="group" aria-label={t("commandbar.scopes")} className="flex flex-wrap items-center gap-1">
          {chips.map((chip) => (
            <button
              key={chip.scope}
              type="button"
              aria-pressed={chip.scope === scope}
              // The field keeps the focus, so the arrows and Enter still work after a click.
              onMouseDown={(event) => event.preventDefault()}
              onClick={() => changeQuery(queryForScope(chip.scope, term))}
              className="cf-focusable flex h-6 items-center gap-1 rounded-full border border-[var(--cf-border)] px-2 text-badge text-[var(--cf-text-muted)] transition-colors hover:bg-overlay-hover hover:text-[var(--cf-text)] aria-pressed:border-[var(--cf-accent)] aria-pressed:bg-[var(--cf-accent-soft)] aria-pressed:text-[var(--cf-text)]"
            >
              {chip.prefix && <span className="font-mono font-semibold">{chip.prefix}</span>}
              {chip.label}
            </button>
          ))}
        </div>
      }
      footer={
        <div className="flex items-center gap-3 text-badge text-[var(--cf-text-muted)]">
          <span className="flex items-center gap-1">
            <Keycap>↑</Keycap>
            <Keycap>↓</Keycap>
            {t("commandbar.hintMove")}
          </span>
          <span className="flex items-center gap-1">
            <Keycap>↵</Keycap>
            {t("commandbar.hintOpen")}
          </span>
          <span className="flex items-center gap-1">
            <Keycap>esc</Keycap>
            {t("commandbar.hintClose")}
          </span>
        </div>
      }
    >
      {sections.map((section) => (
        <div key={section.id} className="mb-1">
          <PickerGroupLabel>
            {t(section.id === "recent" ? "commandbar.recent" : GROUP_LABEL_KEY[section.id])}
          </PickerGroupLabel>
          {section.items.map((item) => {
            const Icon = "filePath" in item.icon ? null : item.icon;
            const filePath = "filePath" in item.icon ? item.icon.filePath : null;
            rowIndex += 1;
            const index = rowIndex;
            const chord = item.shortcut ? bindingFor(item.shortcut, overrides) : null;
            return (
              <button
                key={item.key}
                data-active={index === active}
                onMouseMove={() => setActive(index)}
                onClick={() => choose(item)}
                className={`cf-focusable cf-interactive flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-body ${
                  index === active ? "bg-[var(--cf-accent-soft)]" : "hover:bg-overlay-hover"
                }`}
              >
                {Icon ? (
                  <Icon
                    size={14}
                    className={item.tint ? "shrink-0" : "shrink-0 text-[var(--cf-text-muted)]"}
                    style={item.tint ? { color: item.tint } : undefined}
                    aria-hidden
                  />
                ) : (
                  filePath !== null && <FileTypeIcon path={filePath} size={14} />
                )}
                <span className="shrink-0 truncate">{item.label}</span>
                {item.detail && (
                  <span className="truncate text-badge text-[var(--cf-text-muted)]">{item.detail}</span>
                )}
                {chord && (
                  <span aria-hidden className="ml-auto flex shrink-0 items-center gap-0.5">
                    {chordKeycaps(chord).map((key, i) => (
                      <Keycap key={`${key}-${i}`}>{key}</Keycap>
                    ))}
                  </span>
                )}
              </button>
            );
          })}
        </div>
      ))}
      {/* Three different empty states, because they mean three different things: still walking the
          tree, no repository to walk, and nothing matched. */}
      {wantsFiles && !repoPath ? (
        <p className="px-2 py-3 text-center text-ui text-[var(--cf-text-muted)]">
          {t("common.noProjectOpen")}
        </p>
      ) : wantsFiles && files === null ? (
        <p className="px-2 py-3 text-center text-ui text-[var(--cf-text-muted)]">{t("editor.loading")}</p>
      ) : (
        filtered.length === 0 && (
          <p className="px-2 py-3 text-center text-ui text-[var(--cf-text-muted)]">
            {t("titlebar.noResults")}
          </p>
        )
      )}
    </PickerModal>
  );
}
