import { useEffect, useId, useMemo, useRef, useState } from "react";
import { ArrowLeft, Search, X, type LucideIcon } from "lucide-react";
import { ThemeSettings } from "./ThemeSettings";
import { ProjectsSettings } from "./ProjectsSettings";
import { IntegrationsSettings } from "./IntegrationsSettings";
import { ClaudeSettings } from "./ClaudeSettings";
import { ReviewSettings } from "./ReviewSettings";
import { SddSettings } from "./SddSettings";
import { SkillsSettings } from "./SkillsSettings";
import { McpSettings } from "./McpSettings";
import { AgentConsoleSettings } from "./AgentConsoleSettings";
import { GitSettings } from "./GitSettings";
import { GeneralSettings } from "./GeneralSettings";
import { ShortcutsSettings } from "./ShortcutsSettings";
import { RequirementsSettings } from "./RequirementsSettings";
import { UpdateSection } from "./UpdateSection";
import { ApiSettingsBody } from "../api/ApiSettings";
import { ActivePill } from "../common/ActivePill";
import { IconButton } from "../common/IconButton";
import { Tooltip } from "../common/Tooltip";
import { ResizeHandle } from "../common/ResizeHandle";
import { CARD } from "../common/panelChrome";
import { useLayoutStore } from "../../state/layoutStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useUiStore, type SettingsSectionId } from "../../state/uiStore";
import { useT } from "../../state/languageStore";
import { SETTINGS_SECTIONS, type SettingsSection } from "../../lib/settingsSections";
import { searchSettings, type SettingsMatch } from "../../lib/settingsSearch";
import type { TranslationKey } from "../../lib/i18n/translations";

const NAV_MIN = 160;
const NAV_MAX = 320;

/**
 * One row of the settings nav, wearing the same selected treatment as the Graph/Changes/Editor
 * tabs: the accent fill is the shared [`ActivePill`], so picking a section slides it there rather
 * than repainting two backgrounds.
 *
 * Both groups share the one `layoutId`, deliberately — the pill travels between "Global" and the
 * workspace group as one continuous movement, which is exactly what the eye expects from a single
 * list of sections. It works because every row stays mounted for as long as the nav is open.
 *
 * While searching, the settings that matched are listed under the row, so the answer to "where is
 * the proxy" is on screen before anything is clicked.
 */
function SectionButton({
  id,
  labelKey,
  icon: Icon,
  active,
  matches,
  onSelect,
}: {
  id: SettingsSectionId;
  labelKey: TranslationKey;
  icon: LucideIcon;
  active: boolean;
  matches: readonly string[];
  onSelect: (id: SettingsSectionId) => void;
}) {
  const t = useT();
  const label = t(labelKey);
  return (
    <Tooltip label={label} placement="right">
      <button
        onClick={() => onSelect(id)}
        aria-current={active ? "page" : undefined}
        // Selection changes colour and nothing else — no weight change, exactly like the tabs.
        // Bolding on select re-measures the text (here: 140px → 143px against 141px of room), which
        // wrapped "Workspaces & projects" onto a second line and made the row jump every time it was
        // picked. Colour plus the pill is already the whole signal.
        className={`cf-focusable relative mb-0.5 flex w-full flex-col rounded-md px-2.5 py-1.5 text-left text-body transition-colors ${
          active
            ? "text-[var(--cf-accent)]"
            : "text-[var(--cf-text-muted)] hover:bg-overlay-hover hover:text-[var(--cf-text)]"
        }`}
      >
        {active && <ActivePill layoutId="cf-settings-pill" />}
        {/* Above the pill, which is absolutely positioned over the whole button. Truncating rather
            than wrapping keeps every row exactly one line tall at any nav width — the nav is
            resizable down to 160px, and a longer translation shouldn't be able to reflow it
            either. The full label is on the tooltip. */}
        <span className="relative flex min-w-0 items-center gap-1.5">
          <Icon size={14} className="shrink-0" />
          <span className="truncate">{label}</span>
        </span>
        {matches.map((match) => (
          <span key={match} className="relative truncate pl-5 text-ui text-[var(--cf-text-muted)]">
            {match}
          </span>
        ))}
      </button>
    </Tooltip>
  );
}

function SectionPanel({ section }: { section: SettingsSectionId }) {
  switch (section) {
    case "appearance":
      return <ThemeSettings />;
    case "general":
      return <GeneralSettings />;
    case "keybindings":
      return <ShortcutsSettings />;
    case "projects":
      return <ProjectsSettings />;
    case "git":
      return <GitSettings />;
    case "integrations":
      return <IntegrationsSettings />;
    case "claude":
      return <ClaudeSettings />;
    case "api":
      return <ApiSettingsBody />;
    case "requirements":
      return <RequirementsSettings />;
    case "updates":
      return <UpdateSection />;
    case "review":
      return <ReviewSettings />;
    case "sdd":
      return <SddSettings />;
    case "skills":
      return <SkillsSettings />;
    case "mcps":
      return <McpSettings />;
    case "agentConsoles":
      return <AgentConsoleSettings />;
  }
}

/**
 * Settings, as a page in the main area rather than a modal over everything.
 *
 * It takes the place of the context panel and the active view while open; the navigation, the
 * terminal and the AI panel stay where they are, and the view underneath is hidden, not unmounted,
 * so leaving Settings lands back on it exactly as it was. Back, Escape or any view in the navigation
 * closes it. Fifteen sections outgrew an 880×640 box (`docs/UX-REDESIGN.md` IV.6), and the search
 * box is what makes fifteen sections navigable without reading all of them.
 */
export function SettingsView() {
  const open = useUiStore((s) => s.settingsOpen);
  const closeSettings = useUiStore((s) => s.closeSettings);
  const section = useUiStore((s) => s.settingsSection);
  const setSection = useUiStore((s) => s.openSettings);
  const navWidth = useLayoutStore((s) => s.sizes.settingsNavWidth);
  const setSize = useLayoutStore((s) => s.setSize);
  const commitSize = useLayoutStore((s) => s.commitSize);
  const activeWorkspaceId = useWorkspaceStore((s) => s.activeWorkspaceId);
  const activeWorkspaceName = useWorkspaceStore(
    (s) => s.workspaces.find((w) => w.id === activeWorkspaceId)?.name,
  );
  const t = useT();
  const titleId = useId();
  const searchRef = useRef<HTMLInputElement | null>(null);
  const [query, setQuery] = useState("");

  const matches = useMemo(() => searchSettings(query, t), [query, t]);
  const searching = query.trim() !== "";

  // Escape closes the page from anywhere in it. The search box takes the first Escape for itself
  // when it has text (see its `onKeyDown`), so clearing a search never also throws the page away.
  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") closeSettings();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, closeSettings]);

  // Opening Settings is usually to look for something: the cursor starts in the search box.
  useEffect(() => {
    if (open) searchRef.current?.focus();
  }, [open]);

  if (!open) return null;

  const groupLabel = (group: SettingsSection["group"]) =>
    group === "global"
      ? t("settings.globalGroup")
      : activeWorkspaceName
        ? t("settings.workspaceGroup", { name: activeWorkspaceName })
        : t("settings.workspaceGroupGeneric");

  const renderGroup = (group: SettingsSection["group"], first: boolean) => {
    const rows = SETTINGS_SECTIONS.filter((s) => s.group === group)
      .map((s) => ({ section: s, match: matches.find((m) => m.id === s.id) }))
      .filter((row): row is { section: (typeof SETTINGS_SECTIONS)[number]; match: SettingsMatch } => !!row.match);
    if (rows.length === 0) return null;
    return (
      <>
        <p
          className={`mb-1 ${first ? "" : "mt-4 "}px-2.5 text-badge font-semibold uppercase tracking-wide text-[var(--cf-text-muted)]`}
        >
          {groupLabel(group)}
        </p>
        {rows.map(({ section: item, match }) => (
          <SectionButton
            key={item.id}
            id={item.id}
            labelKey={item.labelKey}
            icon={item.icon}
            active={section === item.id}
            matches={searching ? match.settings : []}
            onSelect={setSection}
          />
        ))}
      </>
    );
  };

  const globalGroup = renderGroup("global", true);
  const workspaceGroup = renderGroup("workspace", globalGroup === null);

  return (
    <section aria-labelledby={titleId} className={`flex h-full min-h-0 flex-col overflow-hidden ${CARD}`}>
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-[var(--cf-border)] px-2">
        <IconButton label="settings.back" icon={ArrowLeft} onClick={closeSettings} />
        {/* A real heading, not a styled paragraph: it is what `aria-labelledby` points at, and the
            section headings below it are `<h3>` — which needs an `<h2>` above them. */}
        <h2 id={titleId} className="shrink-0 text-relaxed font-semibold">
          {t("statusbar.settings")}
        </h2>
        <label className="ml-auto flex w-72 max-w-[50%] items-center gap-1.5 rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 focus-within:border-[var(--cf-accent)]">
          <Search size={13} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />
          <input
            ref={searchRef}
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape" && query !== "") {
                e.stopPropagation();
                setQuery("");
              }
            }}
            placeholder={t("settings.searchPlaceholder")}
            aria-label={t("settings.searchPlaceholder")}
            // WebKit draws its own clear button on a search field; the one below is ours, labelled
            // and translated, so the native one is hidden rather than shown twice.
            className="min-w-0 flex-1 bg-transparent py-1 text-body outline-none [&::-webkit-search-cancel-button]:hidden"
          />
          {query !== "" && (
            <IconButton label="settings.clearSearch" icon={X} onClick={() => setQuery("")} />
          )}
        </label>
      </div>

      <div className="flex min-h-0 flex-1">
        <nav
          aria-label={t("statusbar.settings")}
          style={{ width: navWidth }}
          className="shrink-0 overflow-y-auto border-r border-[var(--cf-border)] p-3"
        >
          {globalGroup}
          {workspaceGroup}
          {matches.length === 0 && (
            <p className="px-2.5 text-ui text-[var(--cf-text-muted)]">
              {t("settings.searchEmpty", { query: query.trim() })}
            </p>
          )}
        </nav>
        <ResizeHandle
          axis="x"
          value={navWidth}
          min={NAV_MIN}
          max={NAV_MAX}
          onChange={(w) => setSize("settingsNavWidth", w)}
          onCommit={(w) => commitSize("settingsNavWidth", w)}
        />
        <div className="flex-1 overflow-auto p-6">
          <div className="mx-auto max-w-2xl">
            <SectionPanel section={section} />
          </div>
        </div>
      </div>
    </section>
  );
}
