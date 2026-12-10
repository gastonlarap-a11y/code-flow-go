/**
 * Archify documents as the diagram editor lists them (20-archify-diagrams.md).
 *
 * One suffix, `.archify.json`, so that no other JSON in a repository — a workflow export, a state
 * machine, a Postman collection — is ever taken for one.
 */
export const ARCHIFY_SUFFIX = ".archify.json";

/** The folder the code map writes its documents into, beside the flows it draws. */
export const ARCHIFY_FOLDER = "codemap";

export function isArchifyDocument(path: string): boolean {
  return path.toLowerCase().endsWith(ARCHIFY_SUFFIX);
}

/**
 * The name a document is saved as for a slug and a diagram type:
 * `codemap/checkout-sequence.archify.json`. `folder` is where the person chose to keep it
 * (DIAG-021) — `""` for the project's root — and the code map's folder when they chose nothing.
 */
export function archifyDocumentPath(slug: string, diagramType: string, attempt = 1, folder: string = ARCHIFY_FOLDER): string {
  const suffix = attempt > 1 ? `-${attempt}` : "";
  const name = `${slug}-${diagramType}${suffix}${ARCHIFY_SUFFIX}`;
  return folder === "" ? name : `${folder}/${name}`;
}

/** A file name a person would choose, from whatever a title says. */
export function archifySlug(title: string): string {
  const slug = title
    .normalize("NFKD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 60)
    .replace(/-+$/, "");
  return slug === "" ? "diagram" : slug;
}

/** The base name an export of a document is offered under. */
export function archifyExportName(path: string): string {
  const name = path.slice(path.lastIndexOf("/") + 1);
  return name.slice(0, name.length - ARCHIFY_SUFFIX.length);
}
