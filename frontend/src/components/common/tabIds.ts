// The ids that tie a tab strip (`Tabs.tsx`) to the panel it controls. Kept outside the component
// file so that file exports only components, which is what lets Vite hot-swap it in place.

/** The ids the two halves of the pattern agree on. Derived from `layoutId`, which is already unique
 *  per strip by contract. */
export const tabId = (layoutId: string, id: string) => `${layoutId}-tab-${id}`;
export const panelId = (layoutId: string, id: string) => `${layoutId}-panel-${id}`;

/**
 * The attributes the panel belonging to a tab has to carry. Spread on whatever element wraps the
 * tab's content:
 *
 * ```tsx
 * <Tabs options={TABS} activeId={tab} onSelect={setTab} layoutId="ai-panel" />
 * <div {...tabPanelProps("ai-panel", tab)}>…</div>
 * ```
 *
 * `focusable` adds `tabIndex={0}`, and defaults to `false` on purpose: the APG only asks for it when
 * the panel has no focusable element to land on. Setting it unconditionally adds a tab stop in front
 * of every panel that already starts with an input — which is most of them here.
 */
export function tabPanelProps(layoutId: string, activeId: string, focusable = false) {
  return {
    id: panelId(layoutId, activeId),
    role: "tabpanel" as const,
    "aria-labelledby": tabId(layoutId, activeId),
    ...(focusable ? { tabIndex: 0 } : {}),
  };
}
