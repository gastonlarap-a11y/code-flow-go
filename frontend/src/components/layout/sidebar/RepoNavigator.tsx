import { Folder } from "lucide-react";
import { useWorkspaceStore } from "../../../state/workspaceStore";
import { useLayoutStore } from "../../../state/layoutStore";
import { ResizeHandle } from "../../common/ResizeHandle";
import { CARD } from "../../common/panelChrome";
import { useT } from "../../../state/languageStore";
import { RepoDetails } from "./RepoDetails";

const SIDEBAR_MIN = 200;
const SIDEBAR_MAX = 440;

/**
 * The context panel of the views that read a repository's history: the open project's branches,
 * remote, stashes, unpushed commits and pull requests.
 *
 * It used to list the workspace's projects too, and expand the active one into this. The list
 * moved to the navigation column, where it is reachable from every view rather than only the four
 * this panel serves (UX-REDESIGN IV.8); what stayed is what those four read. Whether it is visible
 * is still `contextPanelOpen`, whose control is in the status bar.
 */
export function RepoNavigator() {
  const project = useWorkspaceStore((s) => s.activeProject());
  const sidebarWidth = useLayoutStore((s) => s.sizes.sidebarWidth);
  const setSize = useLayoutStore((s) => s.setSize);
  const commitSize = useLayoutStore((s) => s.commitSize);
  const t = useT();

  // Nothing to describe without a project; the view beside it says so (`MainContent`).
  if (!project) return null;

  return (
    <>
      <aside
        aria-label={t("nav.contextPanel")}
        style={{ width: sidebarWidth }}
        className={`flex shrink-0 flex-col overflow-hidden ${CARD}`}
      >
        {/* Which repository the sections below belong to. The navigation column marks it too, but
            that is a column away and this panel can be read without it. */}
        <div className="flex h-9 shrink-0 items-center gap-2 border-b border-[var(--cf-border)] px-3">
          <Folder size={14} className="shrink-0" style={{ color: project.color }} aria-hidden />
          <span className="min-w-0 truncate text-ui font-semibold">{project.name}</span>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto p-3">
          {/* Keyed on the project: a section opened in one repository, or a half-typed branch name,
              is not carried into the next. */}
          <RepoDetails key={project.id} project={project} />
        </div>
      </aside>
      <ResizeHandle
        axis="x"
        value={sidebarWidth}
        min={SIDEBAR_MIN}
        max={SIDEBAR_MAX}
        onChange={(w) => setSize("sidebarWidth", w)}
        onCommit={(w) => commitSize("sidebarWidth", w)}
      />
    </>
  );
}
