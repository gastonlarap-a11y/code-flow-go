import { ChevronLeft, ChevronRight, PanelLeft, Settings, Sparkles, TerminalSquare } from "lucide-react";
import { IconButton } from "../common/IconButton";
import { HeaderContext } from "./HeaderContext";
import { HeaderGitActions } from "./HeaderGitActions";
import { AiActionsMenu } from "./AiActionsMenu";
import { UsageIndicator } from "../usage/UsageIndicator";
import { useUiStore } from "../../state/uiStore";
import { useNavigationStore } from "../../state/navigationStore";
import { useTerminalStore } from "../../state/terminalStore";
import { useT } from "../../state/languageStore";
import { goHistory } from "../../lib/shortcuts";
import { hasContextPanel } from "../../lib/contextPanels";

/**
 * The bar along the bottom of the window: where you are on the left, what you can do on the right.
 *
 * Everything the top header carried except search came down here (UX-REDESIGN IV.7). The header
 * had grown to three zones fighting for one 48px band — context, the search box, a dozen actions —
 * and search, the one thing typed into, was squeezed between them. A full-width bar at the bottom
 * is where desktop tools keep this kind of ambient state (VS Code, Zed), and it frees the top for
 * search and the window's own controls.
 *
 * Not a drag region: every pixel of it is a control or sits between two, and a press that missed a
 * button by a hair would move the window instead.
 */
export function StatusBar() {
  const canGoBack = useNavigationStore((s) => s.canGoBack);
  const canGoForward = useNavigationStore((s) => s.canGoForward);
  const settingsOpen = useUiStore((s) => s.settingsOpen);
  const toggleSettings = useUiStore((s) => s.toggleSettings);
  const aiPanelOpen = useUiStore((s) => s.aiPanelOpen);
  const toggleAiPanel = useUiStore((s) => s.toggleAiPanel);
  const contextPanelOpen = useUiStore((s) => s.contextPanelOpen);
  const toggleContextPanel = useUiStore((s) => s.toggleContextPanel);
  const hasPanel = useUiStore((s) => hasContextPanel(s.activeView));
  const terminalPanelOpen = useTerminalStore((s) => s.panelOpen);
  const toggleTerminalPanel = useTerminalStore((s) => s.togglePanel);
  const t = useT();

  return (
    <footer
      aria-label={t("statusbar.title")}
      className="relative flex h-8 shrink-0 items-center gap-2 border-t border-[var(--cf-border)] px-2"
      style={{ background: "var(--cf-chrome-bg)" }}
    >
      {/* Back/forward walk the view-and-project history, so they sit with the context they move
          through rather than with the window's controls. */}
      <div className="flex shrink-0 items-center gap-0.5">
        <IconButton
          label="titlebar.goBack"
          icon={ChevronLeft}
          shortcut="nav.back"
          disabled={!canGoBack}
          onClick={() => goHistory("back")}
        />
        <IconButton
          label="titlebar.goForward"
          icon={ChevronRight}
          shortcut="nav.forward"
          disabled={!canGoForward}
          onClick={() => goHistory("forward")}
        />
      </div>
      <span className="h-3 w-px shrink-0 bg-[var(--cf-border)]" aria-hidden />

      <HeaderContext />

      <div className="ml-auto flex shrink-0 items-center gap-1">
        <HeaderGitActions />
        <span className="h-3 w-px shrink-0 bg-[var(--cf-border)]" aria-hidden />
        <AiActionsMenu />
        {/* The panel toggles, in the order the panels sit on screen: context on the left, the
            terminal under the view, the AI panel on the right. */}
        {/* Six views have no context column. There the toggle says so and does nothing, instead of
            lighting up and toggling a column nobody can see. `aria-disabled` rather than `disabled`:
            a disabled button receives no pointer events, so its tooltip — the explanation — would
            never show. */}
        <IconButton
          label={hasPanel ? "nav.contextPanel" : "nav.contextPanelNone"}
          // The context panel sits left of the view, so the glyph shows a panel on the left.
          icon={PanelLeft}
          shortcut="panel.sidebar"
          {...(hasPanel
            ? { active: contextPanelOpen, onClick: toggleContextPanel }
            : { "aria-disabled": true, className: "opacity-40" })}
        />
        <IconButton
          label="terminal.toggle"
          icon={TerminalSquare}
          shortcut="panel.terminal"
          active={terminalPanelOpen}
          onClick={toggleTerminalPanel}
        />
        <IconButton
          label="statusbar.aiPanel"
          icon={Sparkles}
          shortcut="panel.ai"
          active={aiPanelOpen}
          onClick={toggleAiPanel}
        />
        {/* The single door to settings. There are other `openSettings` call sites — a "needs a
            token" hint deep-linking into the right form is worth keeping — but this is the one
            that is always visible, so there is one place to look. */}
        <IconButton
          label="statusbar.settings"
          icon={Settings}
          shortcut="app.settings"
          active={settingsOpen}
          onClick={toggleSettings}
        />
        <span className="h-3 w-px shrink-0 bg-[var(--cf-border)]" aria-hidden />
        <UsageIndicator />
      </div>
    </footer>
  );
}
