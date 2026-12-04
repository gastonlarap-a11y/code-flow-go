import { defaultCloneDir, getSetting, setSetting } from "./ipc/commands";

/**
 * Where a workspace's clones go (WS-011). Each workspace remembers the folder last chosen in the
 * clone dialog, so work repositories and personal ones land in different trees — which is also
 * what a `includeIf "gitdir:…"` identity rule keys on. A workspace that never chose one uses the
 * app-wide `default_clone_dir` (DIVERGENCE-WS-a, unchanged).
 */
export const cloneDirKey = (workspaceId: string) => `clone_dir:${workspaceId}`;

export async function cloneDirFor(workspaceId: string): Promise<string> {
  const chosen = (await getSetting(cloneDirKey(workspaceId)))?.trim();
  return chosen || defaultCloneDir();
}

export const rememberCloneDir = (workspaceId: string, dir: string) => setSetting(cloneDirKey(workspaceId), dir);

/** The clone's destination: the base folder joined with the repository's folder name. */
export function cloneDestination(baseDir: string, name: string): string {
  if (!baseDir || !name) return "";
  return `${baseDir.replace(/[\\/]+$/, "")}/${name}`;
}

/**
 * The folder name a URL suggests: its last path segment without `.git`, percent-decoded — an Azure
 * DevOps URL carries `%20` for every space in a project name, and a repository name can too.
 */
export function deriveRepoName(url: string): string {
  const trimmed = url.trim().replace(/\/+$/, "");
  const last = (trimmed.split(/[\\/]/).pop() ?? "").replace(/\.git$/i, "");
  try {
    return decodeURIComponent(last) || "repo";
  } catch {
    // A stray `%` that is not an escape: keep the segment as typed.
    return last || "repo";
  }
}
