import { deleteAdoPat, getSetting, hasAdoPat, renameAdoPat, setAdoPat, setSetting } from "./ipc/commands";
import type { AdoConnection } from "../types/domain";

// The list of connected Azure DevOps organizations, persisted as a single app-setting JSON
// blob — the PATs themselves stay in the OS keychain, keyed per org (`ado-pat:{org}`). Mirrors
// the GitHub connections model so both hosts support several accounts at once.
const KEY = "ado_connections";
// Where a single org lived before multi-org support — read once for back-compat migration.
const LEGACY_ORG_KEY = "ado_default_org";

export async function loadAdoConnections(): Promise<AdoConnection[]> {
  const raw = await getSetting(KEY);
  if (raw) {
    try {
      const parsed = JSON.parse(raw);
      if (Array.isArray(parsed)) return parsed.filter((c): c is AdoConnection => c && typeof c.org === "string");
    } catch {
      /* fall through to legacy */
    }
  }
  // Back-compat: before multi-org support, a single org lived in `ado_default_org`. Surface it
  // as a one-item list (only if its PAT is still saved) so an existing connection isn't lost
  // after upgrading. Once the user adds/removes anything, `ado_connections` becomes authoritative.
  // Existence is the whole question here — the PAT's value was never used, only its presence.
  // Asking `has` instead of `get` is what lets the sidecar keep the secret (DIVERGENCE-SEC-d).
  const legacyOrg = await getSetting(LEGACY_ORG_KEY);
  if (legacyOrg) {
    const saved = await hasAdoPat(legacyOrg).catch(() => false);
    if (saved) return [{ org: legacyOrg }];
  }
  return [];
}

export async function saveAdoConnections(connections: AdoConnection[]): Promise<void> {
  await setSetting(KEY, JSON.stringify(connections));
}

/** Azure DevOps ignores case in organisation names, so this list does too (PROV-050). */
const sameOrg = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();

export type AdoEditProblem = "emptyOrg" | "duplicateOrg";

/**
 * What stops renaming `from` to `to`: no name, or a name another connection already holds. A
 * change of capitals only is allowed — it is the same organisation spelled the way the user wants.
 */
export function adoEditProblem(connections: AdoConnection[], from: string, to: string): AdoEditProblem | null {
  if (!to) return "emptyOrg";
  return connections.some((c) => c.org !== from && sameOrg(c.org, to)) ? "duplicateOrg" : null;
}

/**
 * Applies an edit to one connection: the token moves to the new name inside the keychain, and is
 * replaced only when a new one was typed — an empty field keeps the saved one, which the renderer
 * cannot read (SEC-006). Returns the list as saved.
 */
export async function editAdoConnection(
  connections: AdoConnection[],
  edit: { from: string; to: string; pat: string },
): Promise<AdoConnection[]> {
  const to = normalizeAdoOrg(edit.to);
  const problem = adoEditProblem(connections, edit.from, to);
  if (problem) throw new Error(problem);
  if (to !== edit.from) await renameAdoPat(edit.from, to);
  if (edit.pat.trim()) await setAdoPat(to, edit.pat.trim());
  const next = connections.map((c) => (c.org === edit.from ? { org: to } : c));
  await saveAdoConnections(next);
  return next;
}

/**
 * Adds a connection, or replaces the one naming the same organisation in other capitals — whose
 * token is then removed, so one organisation never holds two keychain entries.
 */
export async function addAdoConnection(
  connections: AdoConnection[],
  org: string,
  pat: string,
): Promise<AdoConnection[]> {
  await setAdoPat(org, pat);
  const replaced = connections.filter((c) => sameOrg(c.org, org));
  for (const old of replaced) if (old.org !== org) await deleteAdoPat(old.org);
  const next = [...connections.filter((c) => !sameOrg(c.org, org)), { org }];
  await saveAdoConnections(next);
  return next;
}

// Accepts a bare org name or a pasted `https://dev.azure.com/<org>` /
// `https://<org>.visualstudio.com` URL and reduces it to the bare name — the Azure DevOps REST
// client builds request paths straight from this value and rejects URLs.
export function normalizeAdoOrg(input: string): string {
  const trimmed = input.trim().replace(/\/+$/, "");
  const devAzureMatch = trimmed.match(/^https?:\/\/dev\.azure\.com\/([^/]+)/i);
  if (devAzureMatch) return devAzureMatch[1]!;
  const visualStudioMatch = trimmed.match(/^https?:\/\/([^./]+)\.visualstudio\.com/i);
  if (visualStudioMatch) return visualStudioMatch[1]!;
  return trimmed;
}
