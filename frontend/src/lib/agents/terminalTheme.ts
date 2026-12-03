import type { ITheme } from "@xterm/xterm";

/**
 * The console's colours, from the app's own tokens (AGT-015).
 *
 * xterm takes concrete colours, and the tokens are `light-dark()` and `color-mix()` expressions that
 * `getPropertyValue` returns unevaluated. So each one is resolved the way the page resolves it: by
 * painting it on a probe element and reading back the computed colour.
 */
export function terminalTheme(): ITheme {
  const probe = document.createElement("span");
  probe.style.display = "none";
  document.body.appendChild(probe);
  const resolve = (token: string, fallback: string) => {
    probe.style.color = `var(${token}, ${fallback})`;
    return getComputedStyle(probe).color || fallback;
  };
  try {
    const background = resolve("--cf-surface", "#1e1e27");
    const foreground = resolve("--cf-text", "#eceef5");
    return {
      background,
      foreground,
      cursor: foreground,
      cursorAccent: background,
      selectionBackground: resolve("--cf-accent-soft", "rgba(120,120,255,0.3)"),
      red: resolve("--cf-danger", "#e5484d"),
      green: resolve("--cf-success", "#30a46c"),
      yellow: resolve("--cf-warning", "#f5a524"),
      blue: resolve("--cf-info", "#3e63dd"),
      magenta: resolve("--cf-group-design", "#d6409f"),
      cyan: resolve("--cf-group-code", "#12a594"),
    };
  } finally {
    probe.remove();
  }
}
