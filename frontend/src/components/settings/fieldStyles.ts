/**
 * Every text input in Settings, and the border and focus ring they share.
 *
 * The exact string used to live in `ProvidersSection` as `inputClass` and was then re-typed by hand
 * in `AzureDevOpsSettings`, `GitHubSettings` and `modelPicker` — four copies of one decision. It is
 * a constant rather than a component because several of these inputs are `<textarea>`s and one is a
 * file path with a browse button glued to it; what they share is the box, not the element. It lives
 * outside `Field.tsx` so that file exports only components, which is what lets Vite hot-swap it.
 */
export const FIELD_INPUT =
  "w-full rounded-md border border-[var(--cf-border)] bg-transparent px-2.5 py-1.5 text-body " +
  "outline-none focus:border-[var(--cf-accent)] disabled:opacity-50";
