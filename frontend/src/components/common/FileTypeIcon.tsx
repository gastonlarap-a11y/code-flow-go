import { useSyncExternalStore } from "react";
import {
  MATERIAL_ICONS_BASE,
  materialIconFor,
  materialIconsReady,
  subscribeMaterialIcons,
} from "../../lib/materialIcons";
import { useThemeStore } from "../../state/themeStore";

interface FileTypeIconProps {
  /** The file's or folder's path; only its last segments are read. */
  path: string;
  dir?: boolean;
  expanded?: boolean;
  size?: number;
}

/**
 * A file's or folder's icon from the Material Icon Theme (`lib/materialIcons.ts`).
 *
 * An `<img>` rather than inlined SVG markup: the icons are the theme's own files, served beside the
 * page, and an image keeps their ids and gradients from colliding with the document's. Decorative —
 * the row beside it always carries the name.
 */
export function FileTypeIcon({ path, dir, expanded, size = 14 }: FileTypeIconProps) {
  const isLight = useThemeStore((s) => s.resolved === "light");
  // Read for its re-render only: the plain file and folder are drawn until the manifest arrives
  // (`lib/materialIcons.ts`), and every icon redraws once when it does.
  useSyncExternalStore(subscribeMaterialIcons, materialIconsReady);
  const file = materialIconFor(path, { dir: dir ?? false, expanded: expanded ?? false, light: isLight });
  return (
    <img
      src={`${MATERIAL_ICONS_BASE}${file}`}
      width={size}
      height={size}
      alt=""
      aria-hidden
      draggable={false}
      className="shrink-0"
    />
  );
}
