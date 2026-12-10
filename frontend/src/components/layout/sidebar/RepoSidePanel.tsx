import { Folder } from "lucide-react";
import { useWorkspaceStore } from "../../../state/workspaceStore";
import { RepoDetails } from "./RepoDetails";

/**
 * The open repository's contents — branches, remote, stashes, unpushed commits, pull requests — as
 * one panel of a view's own side column (UX-REDESIGN IV.14): Changes and the editor show it there,
 * behind their rail, rather than in a column of its own beside theirs.
 */
export function RepoSidePanel() {
  const project = useWorkspaceStore((s) => s.activeProject());
  if (!project) return null;
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex h-9 shrink-0 items-center gap-2 border-b border-[var(--cf-border)] px-3">
        <Folder size={14} className="shrink-0" style={{ color: project.color }} aria-hidden />
        <span className="min-w-0 truncate text-ui font-semibold">{project.name}</span>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto p-3">
        {/* Keyed on the project, as in the context column: nothing half-done carries over. */}
        <RepoDetails key={project.id} project={project} />
      </div>
    </div>
  );
}
