/**
 * Whether a console belongs on screen while `activeWorkspaceId` is the workspace in view (AGT-047).
 *
 * A console launched without a workspace belongs to none and is shown in every one; with no
 * workspace in view, every console is.
 */
export function inWorkspace(session: { workspaceId?: string | null | undefined }, activeWorkspaceId: string | null): boolean {
  return !activeWorkspaceId || !session.workspaceId || session.workspaceId === activeWorkspaceId;
}
