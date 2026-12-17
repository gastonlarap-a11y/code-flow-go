import { Suspense, useEffect, useState, type ReactElement } from "react";
import { lazyRetry } from "./lib/lazyRetry";
import { AnimatePresence, MotionConfig } from "motion/react";
import { FolderGit2, Home } from "lucide-react";
import { useT } from "./state/languageStore";
import { CommandHeader } from "./components/layout/CommandHeader";
import { SidecarBanner } from "./components/layout/SidecarBanner";
import { NavigationSidebar } from "./components/layout/NavigationSidebar";
import { ModuleTabs } from "./components/layout/ModuleTabs";
import { ContextPanel } from "./components/layout/ContextPanel";
import { HomeView } from "./components/home/HomeView";
import { GraphView } from "./components/git/GraphView";
import { ChangesPanel } from "./components/git/ChangesPanel";
import { AiPanel } from "./components/ai/AiPanel";
import { TerminalDock } from "./components/terminal/TerminalDock";
import { CommandPalette } from "./components/layout/CommandPalette";
import { ShortcutsModal } from "./components/layout/ShortcutsModal";
import { OpenPrLinkModal } from "./components/layout/OpenPrLinkModal";
import { UpdateNotesModal } from "./components/layout/UpdateNotesModal";
import { UpdateAlert } from "./components/layout/UpdateAlert";
import { FolderAccessNotice } from "./components/layout/FolderAccessNotice";
import { EmptyState } from "./components/common/EmptyState";
import { Button } from "./components/common/Button";
import { ErrorBoundary } from "./components/common/ErrorBoundary";
import { SkeletonRows } from "./components/common/Skeleton";
import { StatusBar } from "./components/layout/StatusBar";
import { ToastContainer } from "./components/common/Toast";
import { ConfirmModal } from "./components/common/ConfirmModal";
import { useThemeStore } from "./state/themeStore";
import { useUiStore, type MainView } from "./state/uiStore";
import { availableModules, moduleById, modulesInScope, type ModuleId } from "./lib/modules";
import { useWorkspaceStore } from "./state/workspaceStore";
import { useLayoutStore } from "./state/layoutStore";
import { useRepoStore } from "./state/repoStore";
import { useApiStore } from "./state/apiStore";
import { usePreferencesStore } from "./state/preferencesStore";
import { useAiProviderStore } from "./state/aiProviderStore";
import { useLanguageStore } from "./state/languageStore";
import { useAccentStore } from "./state/accentStore";
import { useFetchTimerStore } from "./state/fetchTimerStore";
import { useUpdateStore, CHECK_INTERVAL_MS } from "./state/updateStore";
import { useNavigationStore } from "./state/navigationStore";
import { useTerminalStore } from "./state/terminalStore";
import { useAgentsStore } from "./state/agentsStore";
import { followQueues, useAgentComposerStore } from "./state/agentComposerStore";
import { useAgentTasksStore } from "./state/agentTasksStore";
import { useShortcutsStore } from "./state/shortcutsStore";
import { useDensityStore } from "./state/densityStore";
import { useAmbientStore } from "./state/ambientStore";
import { AGENT_CLI_INTERVAL_MS, useAgentCliStore } from "./state/agentCliStore";
import { useSidecarStore } from "./state/sidecarStore";
import { useGlobalShortcuts } from "./lib/useGlobalShortcuts";
import { startWatching, stopWatching } from "./lib/ipc/commands";
import { onRepoFsChanged } from "./lib/ipc/events";
import { watcherMayRefresh } from "./lib/repoRefreshGate";
import { hasOrigin } from "./lib/lastFetch";

// Split out of the entry chunk. Each of the three is the root of a subtree that pulls its own
// weight in — Monaco for the editor, the whole API client for `ApiView`, twelve settings panels
// for `SettingsView` — and none of them is on the path to the first paint.
//
// `.then` rather than a default export from each: `lazy` wants one, and the codebase exports by
// name everywhere else.
const EditorView = lazyRetry(() =>
  import("./components/editor/EditorView").then((m) => ({ default: m.EditorView })),
);
const ApiView = lazyRetry(() => import("./components/api/ApiView").then((m) => ({ default: m.ApiView })));
// Carries `@dbml/core` — 15 MB, four times Monaco — plus a Monaco instance of its own. Only a user
// who opens the schema designer pays for either.
const DbmlView = lazyRetry(() => import("./components/dbml/DbmlView").then((m) => ({ default: m.DbmlView })));
// Carries React Flow and the whole stencil catalogue, and neither belongs in the first paint of a
// session that never opens a diagram.
const DiagramView = lazyRetry(() =>
  import("./components/diagram/DiagramView").then((m) => ({ default: m.DiagramView })),
);
// Only a user who opens the code map pays for its view; the map itself is built by the backend.
const CodemapView = lazyRetry(() =>
  import("./components/codemap/CodemapView").then((m) => ({ default: m.CodemapView })),
);
// The review history renders saved Markdown; nothing on the first paint needs it.
const ReviewsView = lazyRetry(() => import("./components/review/ReviewsView").then((m) => ({ default: m.ReviewsView })));
// A form and a list; lazy only because nothing on the first paint needs it.
const DbConnectionsView = lazyRetry(() =>
  import("./components/dbconn/DbConnectionsView").then((m) => ({ default: m.DbConnectionsView })),
);
// xterm loads with the first console, inside the view; the view itself is a list and a grid.
const AgentsView = lazyRetry(() => import("./components/agents/AgentsView").then((m) => ({ default: m.AgentsView })));
const SettingsView = lazyRetry(() =>
  import("./components/settings/SettingsView").then((m) => ({ default: m.SettingsView })),
);

/**
 * What each module renders.
 *
 * The registry (`lib/modules.ts`) owns identity, label, icon and scope; this owns the element, and
 * only this, because what lives here is a code-splitting decision rather than a fact about the
 * module. `HomeView`, `GraphView` and `ChangesPanel` stay eager on purpose: Home is the landing
 * view, so its chunk is requested during the first paint anyway and splitting it would only add a
 * round trip, and Graph is one click behind it. The other two are the roots of subtrees that pull
 * their own weight in — Monaco, the whole API client — and neither is on the path to that paint.
 *
 * `Record<ModuleId, …>` is the coupling that matters: registering a module without giving it
 * something to render stops compiling here.
 */
const MODULE_VIEWS: Record<ModuleId, () => ReactElement> = {
  home: () => <HomeView />,
  graph: () => <GraphView />,
  changes: () => <ChangesPanel />,
  review: () => <ReviewsView />,
  editor: () => <EditorView />,
  dbml: () => <DbmlView />,
  diagram: () => <DiagramView />,
  codemap: () => <CodemapView />,
  agents: () => <AgentsView />,
  api: () => <ApiView />,
  dbconnections: () => <DbConnectionsView />,
};

const REPO_MODULES = modulesInScope("repo");
/** Modules that aren't about a repository, so the "no project open" empty state must not swallow
 * them — but that do belong to a workspace. The API client owns the workspace's
 * collections/environments and is expected to be usable before any repo has been added to it; the
 * database connections are the workspace's too (15-dbml.md DBML-023). */
const WORKSPACE_MODULES = modulesInScope("workspace");
/** Modules that follow nothing: Home renders before there is a workspace to belong to, which is
 * the state it is most useful in — it is where the "add a repository" buttons live. */
const APP_SCOPE_MODULES = modulesInScope("app");

/**
 * Which modules have been opened at least once this session.
 *
 * Owned by `App` rather than by `MainContent` because the context panel needs the same answer: both
 * columns keep what they have mounted, and two independently-grown sets would be two answers to one
 * question, drifting the first time one of them is updated somewhere the other is not.
 */
function useVisitedModules(activeView: MainView): ReadonlySet<MainView> {
  const [visited, setVisited] = useState<ReadonlySet<MainView>>(() => new Set([activeView]));

  // Grown during render — React's "adjust state when a prop changes" — so a module is in the set on
  // the very render that first shows it. An effect added it one render late, after a frame with the
  // view switched and its module not yet mounted.
  if (!visited.has(activeView)) {
    const next = new Set(visited).add(activeView);
    setVisited(next);
    return next;
  }
  return visited;
}

function MainContent({ visited }: { visited: ReadonlySet<MainView> }) {
  const activeView = useUiStore((s) => s.activeView);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const project = useWorkspaceStore((s) => s.activeProject());
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const t = useT();

  const workspaceViewOpen =
    workspaceId !== null && WORKSPACE_MODULES.some((m) => m.id === activeView);
  const appViewOpen = APP_SCOPE_MODULES.some((m) => m.id === activeView);

  // The empty state answers "you have no repository open" — true, and useless on Home, which is the
  // screen that exists to fix it.
  if (!project && !workspaceViewOpen && !appViewOpen) {
    return (
      <EmptyState
        icon={FolderGit2}
        title={t("common.noProjectOpen")}
        subtitle={t("common.openProjectHint")}
        // Home is where a repository is added or cloned; one handler for that is already two.
        action={
          <Button size="sm" icon={Home} onClick={() => setActiveView("home")}>
            {t("home.title")}
          </Button>
        }
      />
    );
  }

  // Once a view has been opened it stays mounted (just hidden) so switching tabs doesn't kill
  // in-progress state — the Terminal's shell session, and now also the API client's live
  // WebSocket/MQTT connections and unsaved request drafts, all of which would otherwise be
  // torn down every time you tabbed away. Views never opened yet aren't mounted at all.
  return (
    <>
      {APP_SCOPE_MODULES.filter(({ id }) => visited.has(id)).map(({ id }) => (
        <div key={id} className={activeView === id ? "h-full" : "hidden"}>
          <Suspense fallback={<SkeletonRows count={12} />}>{MODULE_VIEWS[id]()}</Suspense>
        </div>
      ))}
      {project &&
        REPO_MODULES.filter(({ id }) => visited.has(id)).map(({ id }) => (
          <div key={id} className={activeView === id ? "h-full" : "hidden"}>
            <Suspense fallback={<SkeletonRows count={12} />}>{MODULE_VIEWS[id]()}</Suspense>
          </div>
        ))}
      {workspaceId !== null &&
        WORKSPACE_MODULES.filter(({ id }) => visited.has(id)).map(({ id }) => (
          <div key={id} className={activeView === id ? "h-full" : "hidden"}>
            <Suspense fallback={<SkeletonRows count={12} />}>{MODULE_VIEWS[id]()}</Suspense>
          </div>
        ))}
    </>
  );
}

export default function App() {
  const initTheme = useThemeStore((s) => s.init);
  const initLayout = useLayoutStore((s) => s.init);
  const initPreferences = usePreferencesStore((s) => s.init);
  const initLanguage = useLanguageStore((s) => s.init);
  const initAccent = useAccentStore((s) => s.init);
  const initTerminal = useTerminalStore((s) => s.init);
  const initAiProvider = useAiProviderStore((s) => s.init);
  const initShortcuts = useShortcutsStore((s) => s.init);
  const initDensity = useDensityStore((s) => s.init);
  const initAmbient = useAmbientStore((s) => s.init);
  const loadWorkspaces = useWorkspaceStore((s) => s.loadWorkspaces);
  const project = useWorkspaceStore((s) => s.activeProject());
  const workspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const setRepoPath = useRepoStore((s) => s.setRepoPath);
  const isGitRepo = useRepoStore((s) => s.isGitRepo);
  const hasOriginRemote = useRepoStore((s) => hasOrigin(s.remotes));
  const folderDenied = useRepoStore((s) => s.accessDeniedPath !== null);
  const autoFetchSeconds = usePreferencesStore((s) => s.autoFetchSeconds);
  const resolvedTheme = useThemeStore((s) => s.resolved);
  const accentId = useAccentStore((s) => s.accentId);
  const activeView = useUiStore((s) => s.activeView);
  const aiPanelOpen = useUiStore((s) => s.aiPanelOpen);
  const terminalPanelOpen = useTerminalStore((s) => s.panelOpen);
  const commandPaletteOpen = useUiStore((s) => s.commandPaletteOpen);
  const commandPaletteScope = useUiStore((s) => s.commandPaletteScope);
  const commandPaletteQuery = useUiStore((s) => s.commandPaletteQuery);
  const closeCommandPalette = useUiStore((s) => s.closeCommandPalette);
  const settingsOpen = useUiStore((s) => s.settingsOpen);
  const settingsSection = useUiStore((s) => s.settingsSection);
  const agentsMode = useAgentsStore((s) => s.mode);
  const t = useT();
  const shortcutsModalOpen = useUiStore((s) => s.shortcutsModalOpen);
  const closeShortcutsModal = useUiStore((s) => s.closeShortcutsModal);
  const prLinkModalOpen = useUiStore((s) => s.prLinkModalOpen);
  const closePrLinkModal = useUiStore((s) => s.closePrLinkModal);
  const visited = useVisitedModules(activeView);

  useGlobalShortcuts();

  useEffect(() => {
    void (async () => {
      await Promise.all([
        initTheme(),
        initLayout(),
        initPreferences(),
        initLanguage(),
        initAccent(),
        initTerminal(),
        initAiProvider(),
        initShortcuts(),
        initDensity(),
        initAmbient(),
        useAgentCliStore.getState().init(),
        // Startup, not a panel's business. This used to hang off the sidebar's mount, which worked
        // only because the sidebar was always mounted; once the repo navigator moved behind the
        // context panel and Home became the landing view, nothing loaded the workspaces at all —
        // and since the repo modules disable themselves without a project, the one place that
        // loaded them had become unreachable. The app opened on an empty Home and stayed there.
        loadWorkspaces(),
      ]);
      useAccentStore.getState().apply(useThemeStore.getState().resolved);
    })();
  }, [
    initTheme,
    initLayout,
    initPreferences,
    initLanguage,
    initAccent,
    initTerminal,
    initAiProvider,
    initShortcuts,
    initDensity,
    initAmbient,
    loadWorkspaces,
  ]);

  // Kept out of the `init` batch above: every one of those calls the sidecar, so if the core is
  // down they all reject, and the thing that explains why must not be waiting behind them.
  useEffect(() => {
    const unlisten = useSidecarStore.getState().init();
    return () => {
      void unlisten.then((f) => f());
    };
  }, []);

  // The agents' states feed the navigation's badges and the attention toasts whichever view is open, so the
  // store subscribes at start-up rather than when the view first mounts (AGT-012). Outside the batch
  // above for the sidecar's reason: a failure here costs the restored consoles, nothing else.
  useEffect(() => {
    useAgentsStore
      .getState()
      .init()
      .catch(() => {});
    // A prompt queued for a console is sent when its turn ends, whichever view is open (AGT-056).
    followQueues();
    // Losing the saved prompts costs the menu that lists them, nothing else.
    useAgentComposerStore.getState().load().catch(() => {});
  }, []);

  // The tasks are loaded with the workspace, not with the board: an agent that calls its task done
  // while another view is open must still move its card (TASK-003).
  useEffect(() => {
    if (workspaceId) void useAgentTasksStore.getState().load(workspaceId); // load keeps its own error
  }, [workspaceId]);

  // Re-apply the chosen accent whenever the resolved theme or the accent selection changes,
  // since the actual hex differs per theme (a lighter shade is used on dark backgrounds).
  useEffect(() => {
    useAccentStore.getState().apply(resolvedTheme);
  }, [resolvedTheme, accentId]);

  // Single source of truth for which repo the git engine points at — covers manual
  // sidebar clicks *and* the auto-selected first project on load/reload, which
  // previously left branches/commits empty until the user re-clicked it.
  useEffect(() => {
    void setRepoPath(project?.local_path ?? null);
  }, [project?.local_path, setRepoPath]);

  // Switching to a plain folder while a history view is open would leave that view on screen with
  // the navigation no longer listing it — reachable, empty, and with no way back to it (GIT-039).
  useEffect(() => {
    if (isGitRepo !== false) return;
    if (availableModules(isGitRepo).some((m) => m.id === activeView)) return;
    useUiStore.getState().setActiveView("editor");
  }, [isGitRepo, activeView]);

  // The API client's collections, environments, history and cookies belong to the workspace, so
  // a switch has to swap them the way the repo above swaps. Only the id is passed: the store
  // owns the teardown of what the previous workspace left running (live WebSocket/MQTT
  // connections, open request tabs), so there is nothing here to keep in step with it.
  useEffect(() => {
    if (!workspaceId) return;
    void useApiStore.getState().setWorkspace(workspaceId);
  }, [workspaceId]);

  // Looks for a newer release: once on launch, then every hour for as long as the app is open.
  // The focus listener is the catch-up for a machine that slept through several ticks — a
  // laptop reopened on Monday would otherwise keep Friday's answer until the next hour was up.
  // Every one of these is silent unless it finds something; see `checkNow`.
  useEffect(() => {
    void useUpdateStore.getState().loadCurrentVersion();
    void useUpdateStore.getState().checkNow();
    const id = setInterval(() => void useUpdateStore.getState().checkNow(), CHECK_INTERVAL_MS);
    const onFocus = () => {
      const { lastCheckedAt } = useUpdateStore.getState();
      if (lastCheckedAt === null || Date.now() - lastCheckedAt >= CHECK_INTERVAL_MS) {
        void useUpdateStore.getState().checkNow();
      }
    };
    window.addEventListener("focus", onFocus);
    return () => {
      clearInterval(id);
      window.removeEventListener("focus", onFocus);
    };
  }, []);

  // Keeps the agents' CLIs current (CLI-005): a first look ten seconds after launch, out of the way
  // of start-up, then every six hours. Silent unless it updates something or the person asked.
  useEffect(() => {
    const first = setTimeout(() => {
      void useAgentCliStore.getState().check();
    }, 10_000);
    const id = setInterval(() => void useAgentCliStore.getState().check(), AGENT_CLI_INTERVAL_MS);
    return () => {
      clearTimeout(first);
      clearInterval(id);
    };
  }, []);

  // Records every view/project change onto the back/forward history — TitleBar's
  // chevrons just replay entries from this stack.
  useEffect(() => {
    useNavigationStore.getState().push({
      view: activeView,
      projectId: project?.id ?? null,
      settingsSection: settingsOpen ? settingsSection : null,
      agentsMode: activeView === "agents" ? agentsMode : null,
    });
  }, [activeView, project?.id, settingsOpen, settingsSection, agentsMode]);

  // Watch the active project's working tree so external changes — an edit made in the
  // embedded Editor, in VS Code, from a terminal `git` command, anything — show up in
  // Changes/Graph automatically instead of only after the app's own git actions.
  useEffect(() => {
    const path = project?.local_path;
    if (!path) return;
    void startWatching(path);
    return () => {
      void stopWatching(path);
    };
  }, [project?.local_path]);

  useEffect(() => {
    const unlisten = onRepoFsChanged((e) => {
      const activePath = useWorkspaceStore.getState().activeProject()?.local_path;
      if (e.repo_path !== activePath) return;
      // Not while the app is the one rewriting the tree: a checkout or a pull fires this on the
      // leading edge of its own burst, and answering it reads a tree halfway between two branches.
      // Both operations end with their own refresh over the settled result. `watcherMayRefresh`
      // carries the reasoning.
      const repo = useRepoStore.getState();
      if (!watcherMayRefresh(repo)) return;

      // Full refresh, not just status/commits — an external change can just as easily be a
      // branch switch, a stash, or a merge (all of which used to go stale until something
      // else happened to trigger a refresh).
      void repo.refreshAll();
    });
    return () => {
      void unlisten.then((f) => f());
    };
  }, []);

  // Background auto-fetch with a live countdown, gated on a user-configured interval
  // (min 10s, 0 = off). Ticks every second so the status bar can show "next fetch in Ns".
  useEffect(() => {
    // `isGitRepo === false` gates it for the same reason `refreshAll` is gated: fetching a folder
    // with no remote — with no repository at all — is an error on a timer (GIT-039). A repository
    // without `origin` (a fresh `git init`) is the same error on the same timer, so it is gated too,
    // as the fetch on opening is (GIT-056); the countdown starts once the remotes list one. A folder
    // the system will not open stops it too (XLANG-021): every tick would only be refused again.
    if (!autoFetchSeconds || !project?.local_path || isGitRepo === false || !hasOriginRemote || folderDenied) {
      useFetchTimerStore.getState().setRemaining(null);
      return;
    }
    useFetchTimerStore.getState().setRemaining(autoFetchSeconds);
    const id = setInterval(() => {
      const remaining = useFetchTimerStore.getState().remainingSeconds;
      if (remaining === null) return;
      if (remaining <= 1) {
        void useRepoStore.getState().fetch();
        useFetchTimerStore.getState().setRemaining(autoFetchSeconds);
      } else {
        useFetchTimerStore.getState().setRemaining(remaining - 1);
      }
    }, 1000);
    return () => clearInterval(id);
  }, [autoFetchSeconds, project?.local_path, isGitRepo, hasOriginRemote, folderDenied]);

  return (
    // "user": with the system's Reduce Motion on, every motion component skips what moves or
    // resizes — the AI panel's width, the dock's height, a drawer's slide — and keeps only the fade.
    // One switch here rather than `useReducedMotion` in each component, where two had been missed.
    <MotionConfig reducedMotion="user">
      <div className="flex h-screen flex-col overflow-hidden">
        <CommandHeader />
        {/* Above everything, below the header: when the core is down every panel underneath is
            inert, so the explanation cannot be tucked into one of them. */}
        <SidecarBanner />
        {/* Under the top strip, not on the status bar: it is a notice to read, and the bar is a row of
            controls with no room for a sentence. */}
        <div className="relative">
          <UpdateAlert />
        </div>
        {/* The ambient gradients used to sit behind the active view alone, because everything else
            was a flush panel covering them. Now every panel is a card with space around it, so this
            is the canvas the whole app floats on — one layer, shared, rather than a wash per column
            that would have to be kept in step. `index.css` says the same thing from the token side. */}
        <div className="cf-ambient-bg flex min-h-0 flex-1 gap-1.5 overflow-hidden p-2">
          {/* The column that is always there: Home, the repositories, the tools (UX-REDESIGN IV.8). */}
          <NavigationSidebar />
          <div className="flex min-w-0 flex-1 flex-col gap-1.5 overflow-hidden">
            {/* The open repository's sections, over its context panel and the view alike: the row
                needs the width of both to fit eight of them beside an open AI panel. Hidden with
                Settings open, like the two things under it. */}
            <div className={settingsOpen ? "hidden" : "contents"}>
              <ModuleTabs />
              <FolderAccessNotice />
            </div>
            <div className="flex min-h-0 flex-1 gap-1.5 overflow-hidden">
              {/* One boundary per column, keyed on the active module: a view that throws takes its
                  own island down and leaves the rest of the app usable, and walking away from it
                  clears the fallback. Without these, one bad render blanked the entire window. */}
              {/* Settings is a page in this area, not a modal over the window. While it is open the
                  context panel and the view are hidden rather than unmounted: an editor's buffers, a
                  graph's scroll and the PR list (which re-detects its host when Settings closes) are
                  all exactly as they were when it closes. `contents` keeps the wrapper out of the
                  flex row. */}
              <div className={settingsOpen ? "hidden" : "contents"}>
                <ErrorBoundary area={t("nav.contextPanel")} resetKey={activeView}>
                  <ContextPanel visited={visited} />
                </ErrorBoundary>
              </div>
              <div className="flex min-w-0 flex-1 flex-col gap-1.5 overflow-hidden">
                <div className={settingsOpen ? "hidden" : "min-h-0 flex-1 overflow-hidden"}>
                  <ErrorBoundary area={t(moduleById(activeView).labelKey)} resetKey={activeView}>
                    <MainContent visited={visited} />
                  </ErrorBoundary>
                </div>
                {/* Mounted only while open, which is what makes its `lazy` worth anything: rendered
                    unconditionally, its chunk would be requested on the first frame. The boundary
                    wraps the `Suspense`, not the other way round: a `lazy` whose chunk fails to load
                    throws into the nearest boundary, and a settings panel that cannot be fetched
                    should say so. */}
                {settingsOpen && (
                  <div className="min-h-0 flex-1 overflow-hidden">
                    <ErrorBoundary area={t("statusbar.settings")} resetKey={settingsSection}>
                      <Suspense fallback={null}>
                        <SettingsView />
                      </Suspense>
                    </ErrorBoundary>
                  </div>
                )}
                <AnimatePresence initial={false}>
                  {terminalPanelOpen && <TerminalDock key="terminal-dock" />}
                </AnimatePresence>
              </div>
            </div>
          </div>
          <AnimatePresence initial={false}>{aiPanelOpen && <AiPanel key="ai-panel" />}</AnimatePresence>
        </div>
        {/* Full width, under every column: the context and the actions describe the whole window,
            not the view in the middle of it (UX-REDESIGN IV.7). */}
        <StatusBar />
        {/* All three are reachable from the keyboard anywhere in the app, so they're mounted at the
            root rather than inside whichever panel happens to have a button for them. The branch
            switcher used to be a fourth; it is a scope of the palette now. */}
        {commandPaletteOpen && (
          <CommandPalette
            scope={commandPaletteScope}
            initialQuery={commandPaletteQuery}
            onClose={closeCommandPalette}
          />
        )}
        {shortcutsModalOpen && <ShortcutsModal onClose={closeShortcutsModal} />}
        {prLinkModalOpen && <OpenPrLinkModal onClose={closePrLinkModal} />}
        {/* Owns its own open flag rather than one in uiStore: nothing but the update badge and the
            Settings panel ever opens it, and both go through the update store already. */}
        <UpdateNotesModal />
        <ToastContainer />
        <ConfirmModal />
      </div>
    </MotionConfig>
  );
}
