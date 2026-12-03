/**
 * How the agents view arranges its consoles (AGT-011).
 *
 * - `single`: one console at a time, the focused one.
 * - `columns`: side by side, one row.
 * - `grid`: two columns, as many rows as it takes.
 * - `auto`: the squarest grid for the count — 1, 1×2, 2×2, 2×3, 3×3…
 */
export const AGENT_LAYOUTS = ["auto", "single", "columns", "grid"] as const;
export type AgentLayout = (typeof AGENT_LAYOUTS)[number];

export interface GridShape {
  cols: number;
  rows: number;
}

/** The grid for `count` visible consoles. A maximized console is `single` whatever the layout. */
export function gridShape(layout: AgentLayout, count: number): GridShape {
  const n = Math.max(1, count);
  switch (layout) {
    case "single":
      return { cols: 1, rows: 1 };
    case "columns":
      return { cols: n, rows: 1 };
    case "grid":
      return { cols: Math.min(2, n), rows: Math.ceil(n / 2) };
    case "auto": {
      const cols = Math.ceil(Math.sqrt(n));
      return { cols, rows: Math.ceil(n / cols) };
    }
  }
}

/** Which consoles are on screen: in `single`, or with one maximized, only the focused one. */
export function visibleKeys(
  order: readonly string[],
  layout: AgentLayout,
  focused: string | null,
  maximized: string | null,
): string[] {
  if (maximized && order.includes(maximized)) return [maximized];
  if (layout === "single") {
    const one = focused && order.includes(focused) ? focused : order[0];
    return one ? [one] : [];
  }
  return [...order];
}

/**
 * How many mounted consoles draw with WebGL (AGT-015). Browsers cap live WebGL contexts — 16 in
 * Chromium, measured: the 17th makes the oldest one lose its context — and the ones lost first
 * are the first consoles of the grid, blank for the ~3 s xterm waits before falling back. Under
 * the cap, with room left for the app's other canvases, the first consoles get the GPU and the
 * rest start on the DOM renderer, which measured just as smooth under the flow control (AGT-007).
 */
export const WEBGL_PANE_LIMIT = 12;

/** Whether the console at `index` among those on screen draws with WebGL. */
export function usesWebgl(index: number): boolean {
  return index >= 0 && index < WEBGL_PANE_LIMIT;
}

export function isAgentLayout(value: unknown): value is AgentLayout {
  return typeof value === "string" && (AGENT_LAYOUTS as readonly string[]).includes(value);
}
