// The file and folder icons of VS Code's Material Icon Theme (`material-icon-theme`, MIT).
//
// The SVGs are never imported: `materialIcons()` in `vite.config.ts` serves them as files under
// `MATERIAL_ICONS_BASE`, so the WebView fetches the few a screen shows. The package's manifest —
// which name and extension wears which icon — is 455 KB of JSON and would have grown the entry
// chunk by that much (measured: 1.53 MB → 1.98 MB), parsed at every launch. It is loaded instead
// as a chunk of its own, started the moment this module is first imported; until it arrives every
// file is drawn as the plain file and every folder as the plain folder. The package's JS
// (`generateManifest`, which pulls in chroma-js) is not used.

/** Where the SVGs are served from, relative to the page (the build's `base` is `./`). Must match
 * the directory `materialIcons()` in `vite.config.ts` serves and emits. */
export const MATERIAL_ICONS_BASE = "material-icons/";

type Lookup = Readonly<Record<string, string | undefined>>;

interface LookupSet {
  fileNames: Lookup;
  fileExtensions: Lookup;
  folderNames: Lookup;
  folderNamesExpanded: Lookup;
}

/** The part of the package's `dist/material-icons.json` this lookup reads. */
export interface MaterialIconManifest extends LookupSet {
  light: Partial<LookupSet>;
  iconDefinitions: Readonly<Record<string, { iconPath: string } | undefined>>;
}

/** Extensions CoraFlow edits that the theme has no icon for. */
const OWN_EXTENSIONS: Lookup = { dbml: "database" };

let manifest: MaterialIconManifest | null = null;
const listeners = new Set<() => void>();

/** Installs the manifest the lookup reads and redraws every icon on screen. */
function setMaterialIconManifest(next: MaterialIconManifest): void {
  manifest = next;
  for (const listener of listeners) listener();
}

/** For `useSyncExternalStore`: notified once, when the manifest arrives. */
export function subscribeMaterialIcons(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

/** For `useSyncExternalStore`: whether the names can be told apart yet. */
export function materialIconsReady(): boolean {
  return manifest !== null;
}

/** Loads the manifest. Started once, below; exported so a test can wait for it. */
export const materialIconsLoaded: Promise<void> = import("material-icon-theme/dist/material-icons.json").then(
  (module) => {
    // Assigned through the annotated type, not cast: the JSON's inferred type is checked against
    // the shape this lookup relies on.
    const loaded: MaterialIconManifest = module.default;
    setMaterialIconManifest(loaded);
  },
  (error: unknown) => {
    // Nothing breaks without it — the plain icons stay — but it should never happen: the JSON is
    // part of the build.
    console.warn(`[icons] the file icon manifest did not load: ${String(error)}`);
  },
);

export interface MaterialIconOptions {
  /** The path is a folder. */
  dir?: boolean;
  /** The folder is open in its tree. */
  expanded?: boolean;
  /** The app is in its light mode: the theme has darker variants of a few icons for it. */
  light?: boolean;
}

function lookup(set: MaterialIconManifest, key: keyof LookupSet, name: string, isLight: boolean): string | undefined {
  return (isLight ? set.light[key]?.[name] : undefined) ?? set[key][name];
}

/** The icon id for a file: exact name first, then the longest extension the theme knows. */
function fileIconId(set: MaterialIconManifest, path: string, isLight: boolean): string {
  const segments = path.toLowerCase().split(/[\\/]/);
  const name = segments.at(-1) ?? "";
  // A few keys carry their parent folder (`.config/stylelintrc`, `src/bashly-strings.yml`).
  const withParent = segments.slice(-2).join("/");
  const byName = lookup(set, "fileNames", withParent, isLight) ?? lookup(set, "fileNames", name, isLight);
  if (byName) return byName;

  // `x.d.ts` tries `d.ts` before `ts`, the way VS Code resolves a compound extension — and, as
  // there, a hidden file's leading dot counts too: `.env` is read as the extension `env`.
  const parts = name.split(".");
  for (let i = 1; i < parts.length; i += 1) {
    const ext = parts.slice(i).join(".");
    const byExt = lookup(set, "fileExtensions", ext, isLight) ?? OWN_EXTENSIONS[ext];
    if (byExt) return byExt;
  }
  return "file";
}

function folderIconId(set: MaterialIconManifest, path: string, expanded: boolean, isLight: boolean): string {
  const name = (path.split(/[\\/]/).filter(Boolean).at(-1) ?? "").toLowerCase();
  const byName = lookup(set, expanded ? "folderNamesExpanded" : "folderNames", name, isLight);
  return byName ?? (expanded ? "folder-open" : "folder");
}

/** The SVG file name (`typescript.svg`, `folder-src-open.svg`) that draws `path`. */
export function materialIconFor(path: string, options: MaterialIconOptions = {}): string {
  const expanded = options.expanded ?? false;
  if (!manifest) return options.dir ? (expanded ? "folder-open.svg" : "folder.svg") : "file.svg";
  const isLight = options.light ?? false;
  const id = options.dir ? folderIconId(manifest, path, expanded, isLight) : fileIconId(manifest, path, isLight);
  // The definition's own file, not `${id}.svg`: 72 icons are clones stored as `<id>.clone.svg`.
  const iconPath = manifest.iconDefinitions[id]?.iconPath;
  return iconPath ? iconPath.slice(iconPath.lastIndexOf("/") + 1) : `${id}.svg`;
}
