# UX Redesign — audit, specification and phased implementation plan

> Written 2026-08-01 against v1.8.0. This document is the contract for the visual/UX overhaul:
> Part I is what exists (every claim carries a `file:line` you can grep), Part II is what we are
> building instead, Part III is the order we build it in. Nothing in here changes IPC contracts,
> persisted keys, or the sidecar — this is renderer-only.
>
> Direction chosen by the operator: **hybrid** — professional density (Linear/VS Code) in work
> zones (trees, diffs, editor, terminal), air and clarity (Notion) in configuration and action
> surfaces (Settings, modals, PR/AI panels). The operator's core complaint, verified
> quantitatively below: *controls are tiny and it is unclear what each one does*.

---

## Part I — Current state (audit)

### I.1 The control problem, in numbers

- **388 `<button>` elements** across ~100 component files, with **no shared Button primitive**.
  38 near-duplicate "primary button" className strings exist (all containing
  `bg-[var(--cf-accent)]`), drifting in padding (`px-2`/`px-2.5`/`px-3`), height and
  disabled-state opacity (`40` vs `50`).
- **Tooltips**: no Tooltip component exists anywhere. All labeling is the native `title`
  attribute (slow, unstyled, not keyboard/touch-accessible). 236 `title={t(...)}` uses are
  properly i18n'd; only 29 `aria-label`s exist in the whole app — 3 of them hardcoded English
  (`TitleBar.tsx:40,47,54`).
- **19 icon-only buttons have neither `title` nor `aria-label`** — 14 of them are the modal
  close `X` (e.g. `CloneRepoModal.tsx:103`, `ShortcutsModal.tsx:73`, `ConflictResolveModal.tsx:95`).
- **Icon sizes**: 444 of 570 lucide instances (78%) are ≤12px. Sizes above 16px are practically
  absent (16 instances app-wide).
- **Hit targets**: the most common icon-button box is 20px (`h-5 w-5` ×35); `h-4 w-4` (16px)
  exists (`GitSection.tsx:57`, `ProjectRow.tsx:163`). WCAG 2.2 SC 2.5.8 sets 24px as the floor.
- **Hover-only controls**: 32 `group-hover:*` reveals across 17 files — worst in
  `GitSection.tsx` (8) and `ProjectRow.tsx` (6). Row actions (rename/delete/merge branch, stash
  apply/pop/drop, move project) are invisible until the pointer rests on the exact row; nothing
  signals they exist.
- **22 files hand-roll a modal shell** (backdrop + panel + own escape/backdrop-click handling);
  only `ConfirmModal` centralizes it, and only for confirms.
- **Icon polysemy** (meaning depends on a tooltip half the buttons don't have):
  - `Square` = "stop process" (`DebugPanel.tsx:148`, `ChatPanel.tsx:131`, `RunnerModal.tsx:686`…)
    **and** "maximize window" (`TitleBar.tsx:51`).
  - `X` = close modal / cancel in-flight send (`RequestBuilder.tsx:838`) / remove item
    (`ProvidersSection.tsx:567`) / clear filter.
  - `Trash2` = two different severities on one screen (`SkillsSettings.tsx:215` delete skill vs
    `:321` delete file inside it).
  - `Sparkles` = fourteen unrelated AI actions with no secondary cue.

### I.2 The typography problem

There is no type scale. Text size is an arbitrary pixel value chosen per component:
`text-[11px]` ×308 · `text-[12px]` ×281 · `text-[13px]` ×148 · `text-[10px]` ×104 ·
`text-sm` ×23 · fractional oddities (`text-[10.5px]` ×7). **92% of sized text is ≤13px.**
Line height is picked independently (`leading-snug`/`-relaxed`/`-5`/`-none`/arbitrary), never
paired with size. Weights are the one consistent axis (`font-medium`/`font-semibold` dominate).

### I.3 What the visual system already does well (keep all of this)

- **Token discipline**: every UI gray routes through `--cf-*` variables (`index.css:9-27`);
  zero raw Tailwind gray families anywhere. 24 code themes drive both app chrome and Monaco
  from one palette (`lib/codeThemes.ts`); 8 curated accents (`state/accentStore.ts`) that code
  themes cannot override (`codeThemes.ts:680-686`).
- **The eyebrow label** (`text-[11px] font-semibold uppercase tracking-wide text-muted`) — used
  67× across 30+ files; the one genuine system-wide convention.
- **`ActivePill`** (`common/ActivePill.tsx`) — the shared selection indicator (`motion`, formerly framer-motion),
  already reused by the view tabs and Settings nav.
- **`Select`** (`common/Select.tsx`) — the most mature primitive; keep as the model for how new
  primitives should feel. Since W2 it stands on the kit's `Select` (see II.3).
- Solid theme-token borders (no translucent hairline soup), minimal shadows, `cf-orb-*` loading
  animation already respecting `prefers-reduced-motion`.

### I.4 The visual system gaps

- `@theme` declares exactly one token (`--font-sans`, `index.css:5-7`). No `--font-mono`
  (mono is `ui-monospace, monospace` literals), no type scale, no spacing/radius/overlay tokens.
- **Focus is nearly invisible**: `focus-visible` appears in 3 files (9 uses). Inputs get a
  border-color change only; buttons and rows mostly have no focus indicator at all.
- **Hovers snap**: most `hover:bg-*` states carry no transition class.
- Overlay opacities are unregulated: modal scrims range `bg-black/10`–`/40` per modal; hover
  overlays use nine different opacity steps (`0.03`–`0.4`).
- The dark palette is defined **three times** in `index.css` (`[data-theme="dark"]` :30-47,
  `@media (prefers-color-scheme: dark)` :50-67, plus `codeflow-dark` in `codeThemes.ts`).
- **Panel-chrome schism**: Editor+API share the `CARD` language (`api/panelChrome.ts` —
  rounded-xl + border + shadow, explicitly copied so those two views match), while
  Sidebar/AiPanel are flush asides and Settings invents its own; header bars are hand-set at
  `h-8`/`h-9`/`h-10` per area, and the icon-button hover treatment is copy-pasted per file.

### I.5 The navigation problems

- **Four views** (`uiStore.ts:6`: `graph | changes | editor | api`) but the API view is a
  second-class citizen: not in the TabBar (`TabBar.tsx:24-28` renders only three pills), tucked
  in `WorkspaceMenu` — a full animated dropdown built for N tools that contains one
  (`WorkspaceMenu.tsx:28-30`) — with no `Mod+4` shortcut, excluded from `Mod+Alt+←/→` cycling
  (`shortcuts.ts:55`).
- **The AI panel is a priority stack, not tabs** (`AiPanel.tsx:114-142`: link-PR > selected PR >
  Analyze > Chat). "Analyze changes" is reachable only from a small icon inside the Changes
  view's unstaged-header (`ChangesPanel.tsx:466-478`) — undiscoverable from the panel itself.
- **Four incompatible sub-navigation idioms**: TabBar pills, ApiSidebar's local tab strip
  (`ApiSidebar.tsx:224-228`), Editor's icon rail (`EditorView.tsx:519-549`), Settings' vertical
  list (`SettingsView.tsx:44-60`).
- **Settings has 7 scattered entry points** (StatusBar gear, `Mod+,`, palette, ShortcutsModal
  link, two `PullRequestsSection` deep-links, `ChatModelPicker`, `ChatPanel` nudge).
- **Back/forward is shallow** (`navigationStore.ts` replays `{view, projectId}` only) — Settings
  sections, API tabs, open files and AI panel state don't participate.
- The sidebar's project row is the *only* route to PR linking/connecting/creating
  (`PullRequestsSection.tsx`) even though PR review happens in the AI panel.

### I.6 Constraints any implementation must respect

From the renderer conventions in `AGENTS.md` and the code:
1. `FileTree`/`CollectionTree` are virtualized; row height is seeded (`estimateSize: () => 24`,
   `FileTree.tsx:491`, `CollectionTree.tsx:476`). Density changes touch both flatten libs and
   their tests; nothing may assume rows are mounted.
2. Drag-and-drop is pointer-driven (`lib/pointerDrag.ts`); never HTML5 `draggable`.
3. Monaco enters only via `lib/monacoEditor.ts`, always behind `lazy()`.
4. Every new label/tooltip lands in both locales, `lib/i18n/en.ts` and `lib/i18n/es.ts`
   (`es.ts` is typed against `en.ts`, and `scripts/i18n-parity.test.mjs` also catches duplicates).
5. Tests are node-env (no jsdom): primitives are tested through their pure logic (variant
   resolution, label requirements, keyboard state machines), not their render. **Decision**:
   jsdom stays out for now — the primitives below are deliberately thin over native elements,
   and CDP smoke passes cover the rendered behaviour. Revisit only if a primitive accumulates
   untestable branching.
6. Sentinel error prefixes and snake_case payloads are contracts; redesigned error UI keeps
   matching them by substring.

---

## Part II — Specification

### II.1 Operating principles (the hybrid, made concrete)

| Zone | Language | Surfaces |
|---|---|---|
| **Work** — dense, quiet, keyboard-first | 24px rows, 13px text, CARD chrome | FileTree, CollectionTree, diffs, Graph, Editor, Terminal, transcript lists |
| **Decide** — airy, labeled, self-explanatory | 15px body, visible text on buttons, generous padding | Settings, all modals, PR review actions, AI panel actions, empty states, onboarding |

**Non-negotiable minimums** (enforced by the primitives, not by review):
- Interactive hit target ≥ **24×24px** everywhere; ≥ **28×28px** in "decide" zones.
- UI text ≥ **12px**; 10–11px reserved for eyebrows and badges only.
- Every icon-only control has a tooltip **by construction** (the primitive's label prop is
  required and feeds both tooltip and `aria-label`).
- Visible `focus-visible` ring on everything interactive.
- Icons ≥ **14px** in toolbars, ≥ **16px** in rails; ≤12px only inside badges.
- Nothing conveyed by color alone; hover-revealed actions always have a persistent affordance.

### II.2 Design tokens (all in `index.css` `@theme`)

```css
@theme {
  --font-sans: "Inter", -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif;
  --font-mono: "JetBrains Mono", ui-monospace, "SF Mono", Menlo, monospace;   /* NEW */

  /* Type scale — size and line-height always travel together (NEW) */
  --text-badge: 11px;   --text-badge--line-height: 16px;  /* eyebrows, badges — floor */
  --text-ui: 12px;      --text-ui--line-height: 18px;     /* dense-zone default */
  --text-body: 13px;    --text-body--line-height: 20px;   /* lists, inputs */
  --text-relaxed: 15px; --text-relaxed--line-height: 22px;/* decide-zone body */
  --text-title: 18px;   --text-title--line-height: 26px;  /* modal/section titles */

  /* Radius scale (matches current de-facto tiers) */
  --radius-control: 6px;   /* buttons, inputs (today rounded-md) */
  --radius-card: 12px;     /* CARD panels (today rounded-xl) */

  /* Overlay scale — replaces the nine ad-hoc opacities */
  --overlay-hover: 0.05;   --overlay-active: 0.09;   --overlay-scrim: 0.35;
}
```

Plus, as `--cf-*` custom properties beside the existing ones:
- `--cf-focus-ring: 0 0 0 2px color-mix(in oklab, var(--cf-accent) 60%, transparent)` —
  applied via a shared `.cf-focusable` rule: `&:focus-visible { outline: none; box-shadow: var(--cf-focus-ring); }`.
- A base transition rule for interactive elements: `transition: background-color 150ms, border-color 150ms, color 150ms` (respecting `prefers-reduced-motion`).
- **Consolidate the dark palette to one definition**: keep `[data-theme="dark"]` as the single
  source; the `prefers-color-scheme` media block reduces to setting `data-theme` semantics only
  (themeStore already stamps the attribute on boot — `state/themeStore.ts`), deleting the
  duplicated variable block at `index.css:50-67`.

Migration note: text tokens are adopted **by area during Phase C**, not by a global
find-and-replace — each `text-[Npx]` is mapped to the nearest token when its area migrates, so
every visual change ships reviewed, in context.

### II.3 New primitives (`components/common/`)

Sketched APIs; all follow `Select.tsx`'s conventions (named export, i18n'd, theme tokens only).

Since the adoption of `@galarap/ui` (wave W1), `Button` and `IconButton` render the kit's `Button`
and `Checkbox` renders the kit's (Base UI's: a `role="checkbox"` element beside a hidden input).
Their APIs and their look did not change: `lib/ui/controlStyles.ts` still decides every visible
value, and `lib/ui/kitControls.ts` hands those classes to the kit and cancels what the kit adds.
A `className` from a caller is now merged with tailwind-merge rather than appended, so it replaces
the control's own class of the same group — which is why callers keep to layout.
`Skeleton` (wave W2) renders the kit's block, which adds `aria-hidden`; `.cf-skeleton` still
draws it, and wins over the kit's pulse for the same reason as `.cf-focusable` below.
`Select` (wave W2) renders the kit's `Select` — Base UI's: a `<button role="combobox">`, a listbox
in a portal and a hidden input beside the trigger — with its props unchanged and its look from
`kitControls.ts`. The list opens beside the trigger (`alignItemWithTrigger={false}`), below it or
above when there is no room, at the trigger's width or, with `fitOptions`, its options' width.
Three things a person can tell apart from before: typeahead, the long list scrolled to the chosen
option on opening, and a list with nothing chosen opening with no option highlighted until the
pointer or a key reaches one. `[data-slot="select-positioner"]` sits at `z-index: 9999` in
`index.css`, above any modal, as the old list did. A component test opens it with
`common/selectTesting.ts` (from the keyboard: under jsdom a simulated click toggles it erratically).
`Modal` (wave W3) renders the kit's `Dialog`, with its props unchanged and its look from
`kitControls.ts`. Base UI traps Tab and gives focus back on closing; the dialog is `trap-focus`, so
the page is neither scroll-locked nor made inert, as before. Its portal renders into a `<span
class="contents">` in the modal's own place in the tree, not at the end of `<body>`: the modal stacks
among its neighbours as the inline overlay it was, so a toast raised while it is open is still drawn
above its scrim. The scrim (`.cf-scrim`) is painted on the kit's viewport, the panel's parent, as it
always was — painted on a sibling backdrop its blur moved every pixel of the panel by a level or two.
What a person can tell apart: the Tab trap wraps one frame later, and arrow, Home and End keys no
longer leave the panel for window listeners.
`ContextMenu` (wave W3) renders the kit's `DropdownMenu`, not its `ContextMenu`: Base UI's context
menu is always modal — it covers the page, so a wheel does not scroll, a click outside does not
reach what it lands on, and a right click on another row does not reopen the menu there — and
CoraFlow's never was. Opened at the caller's point with `modal={false}`, held 4px inside the window,
it keeps its keyboard (now Base UI's, with typeahead), closes before the item runs, and closes on
Escape, Tab, a click outside, a scroll or a resize, without moving focus. Differences: focus follows
the pointer onto an item (the ring is suppressed while it is hovered), a `disabled` item — which no
caller passes — looks disabled and cannot be clicked, and near the window's edge the menu can sit a
half pixel from where the old clamp put it.
The toasts (wave W3) are the kit's `Toast` parts. `pushToast`, `pushErrorToast` and `dismissToast`
keep their signatures but forward to one `createToastManager()` in `toastStore.ts`; the store holds no
list of its own, and the kit's manager keeps what is raised before `ToastContainer` mounts. The look,
the place (top right under the header, oldest first), the five seconds, copy on errors, the
selectable message and the layering (over an open modal, under `ConfirmModal`) are CoraFlow's, from
`kitControls.ts`; the viewport renders in place, as `Modal` does, and every toast stays up — Base UI
would hide all but the newest three. Swipe to dismiss is off, so a drag selects the message. What a
person can tell apart: the pointer or focus on any toast pauses all of them, not only that one; F6
moves focus to the toasts and each toast is itself a Tab stop; an error is announced through a
hidden `alert` and the toast is an `alertdialog` (the rest are a `dialog`, announced by the
viewport's polite live region). That hidden `alert` moves the text and shadow of an error toast by
one or two colour levels on screen.
`Tooltip` (wave W4) stands on the kit's `Tooltip`, with its props and its 60 callers unchanged: the
child becomes the trigger through `render`, the bubble keeps CoraFlow's look from `kitControls.ts`,
shows after 300ms on hover and at once on keyboard focus, hides on a click, and stays `aria-hidden`
with no `aria-describedby`. It sits flush against its trigger and may reach the window's edge, as the
anchored popover did (its `[margin:6px]` lost to `m-0`, so there never was a gap), above every layer
at `z-[9999]`. What a person can tell apart: Escape now closes it, and Base UI places it on whole
pixels, so its text can sit a quarter pixel from where CSS anchoring put it.
`TextField` and `TextArea` (wave W5) render the kit's `Input` (an `<input>` inside a bordered
wrapper, which takes `className`) and `Textarea`, each with a `look` that names one of the five boxes
CoraFlow's fields already had — `dialog` (the agent dialogs), `compact` (the refusal list), `card`
(the database connections form), `settings` and `panel` (the API's streaming and gRPC panels). The
looks stay five on purpose: making them one would be a visible change and a decision of its own.
Every other prop reaches the field (`value`, `onChange`, `ref`, `aria-invalid`), focus still turns
the border accent (or draws `card`'s ring), and a caller's `className` is layout only. Base UI gives
the `<input>` an `id` of its own; nothing else a person can tell apart changes. The 70 fields that
shared a box constant moved; the 73 that each spell their own box are a backlog that
`scripts/ui-conventions.test.mjs` only lets shrink, and a new component may not draw one.

```tsx
// Button.tsx — absorbs the 38 drifted variants.
type ButtonProps = {
  variant: "primary" | "secondary" | "ghost" | "danger";
  size?: "md" | "sm";              // md: h-8 text-body (decide zones); sm: h-7 text-ui (dense)
  icon?: LucideIcon;               // optional leading icon, size derived from `size`
  pending?: boolean;               // disables + swaps icon for spinner; prevents double-submit
  children: ReactNode;             // visible text — REQUIRED (icon-only goes to IconButton)
} & ButtonHTMLAttributes<HTMLButtonElement>;

// IconButton.tsx — the only sanctioned icon-only control.
type IconButtonProps = {
  label: TranslationKey;           // REQUIRED — feeds Tooltip AND aria-label; typed, so an
                                   // unlabeled icon button is a compile error, not a review nit
  icon: LucideIcon;                // rendered ≥14px
  size?: "md" | "sm";              // md: 28px box (decide); sm: 24px box (dense) — nothing smaller
  shortcut?: ShortcutCommandId;    // appends the live binding to the tooltip (generalizes
                                   // StatusBar's hint() pattern — StatusBar.tsx:28-56)
  variant?: "ghost" | "danger";
};

// Tooltip.tsx — replaces native `title` app-wide.
// Anchored, ~300ms delay, styled with theme tokens, shows optional shortcut chip.
// Renders nothing for touch/`prefers-reduced-motion` differences it can't honor — but the
// aria-label remains, so accessibility never depends on it.

// Modal.tsx — absorbs the 22 hand-rolled shells and the 14 unlabeled X buttons.
type ModalProps = {
  title: TranslationKey;           // becomes the h1 + aria-labelledby
  size?: "sm" | "md" | "lg";
  onClose: () => void;             // wired to: labeled X (IconButton), Escape, scrim click
  footer?: ReactNode;              // right-aligned Button row
};
// Focus moves in on open, is trapped, returns to trigger on close. Scrim uses --overlay-scrim.
// Built on native <dialog> for the trap/inert semantics.

// Tabs.tsx — one sub-navigation idiom for sections-within-a-panel.
// Generalizes ProviderTabs; uses ActivePill for the indicator; keyboard: ←/→ + Home/End.
// Adopters: ApiSidebar's Collections/Environments/History strip, EnvironmentModal's tab bar,
// RequestBuilder's panel tabs, AiPanel's new tabs (II.5).

// PanelHeader.tsx — one header bar: h-9, border-b, title slot (eyebrow style), actions slot
// (IconButtons). Absorbs the ad-hoc h-8/h-9/h-10 headers (AiPanel.tsx, ApiSidebar, Settings).

// RowActions.tsx — persistent "…" (MoreHorizontal) menu for row-level actions.
// Replaces the 32 group-hover reveals. The trigger is always visible at reduced opacity
// (not opacity-0), 24px hit box; menu items are icon+text, keyboard navigable.
// Adopters: GitSection branch/stash/remote rows, ProjectRow, FileTree/CollectionTree rows
// (careful: rendered inside virtualized rows — the menu itself portals to body, so row
// unmount on scroll closes it; that behaviour is correct and cheap).
```

**Icon dictionary** (one icon = one meaning; enforced by review + this table):

| Icon | Only meaning | Displaced usages |
|---|---|---|
| `Square` (filled) | stop a running process | TitleBar maximize → OS-native chrome glyphs (`Minus`/`Copy`-style or platform CSS) |
| `X` | dismiss/close a surface | "remove item" → `Trash2`; "cancel in-flight" → `Square`; "clear filter" → `XCircle` inside the input |
| `Trash2` | destructive delete (always `danger` variant) | — |
| `Eraser` | empty an ephemeral view — a stream transcript, the debug console | displaced `Trash2` at `stream/shared.tsx` (C2b) and `DebugPanel` (C4); nothing stored is lost |
| `Sparkles` | AI action **category** — never alone: always icon+text (`Button`), or `IconButton` whose tooltip names the specific action | 14 sites |
| `RotateCw` | refresh/re-check · `RotateCcw`: reset to default | codified, already mostly true |
| `GitBranch` | a branch | the Changes module → `FileDiff` (IV.7) |
| `GitGraph` | the commit history (Graph module) | `History`, which reads as "recently used" |
| `Database` | a database connection | the schema designer → `TableProperties` (IV.7); the connections module had `Cable` |
| `PanelLeft` | show/hide the context panel (it sits left of the view) | `PanelRight`, which pointed at the wrong side |
| `Bot` | the Claude Code engine (`aiProviders.ts`) | not the agents view, which is many engines at once |
| `LayoutPanelLeft` | the agents view: a list beside a grid of consoles (`22-agent-terminals.md`) | — |
| `Link2` | mirror typing across linked consoles (agents view) | — |

### II.4 Panel chrome: resolving the schism

- **Work zones keep and extend `CARD`** (`api/panelChrome.ts` graduates to
  `components/common/panelChrome.ts`): Editor and API keep it; Graph and Changes adopt it so
  all four *views* read as one family.
- **Docked asides stay flush** (Sidebar, AiPanel, TerminalDock): full-height, single border,
  no radius — documented as the intentional second language for chrome that touches the window
  edge. Both asides adopt `PanelHeader`.
  **Superseded by Phase 3 of `docs/REDESIGN-PROPOSAL.md` (§4.6).** The second language is gone:
  nothing touches the window edge any more, so every panel wears `CARD` and floats over the ambient
  background. `PanelHeader` stands. See `components/common/panelChrome.ts` for the current rule.
- **Settings moves to the "decide" language**: `text-relaxed` body, `md` buttons with visible
  text, airier section spacing — it is the app's most label-hungry surface and today it is as
  cramped as the trees.

### II.5 Navigation redesign

1. **API becomes a first-class view**: fourth pill in the TabBar (`TabBar.tsx:24-28` +
   `WORKSPACE_VIEWS` gating stays — the pill renders regardless of project, like today's menu),
   `Mod+4` in `shortcuts.ts`, included in `VIEW_ORDER` cycling (`shortcuts.ts:55`).
   **`WorkspaceMenu.tsx` is deleted** — it is an N-tool menu shipping with one tool; if a second
   workspace tool ever exists, the TabBar grows a pill or the menu returns *with content*.
2. **AiPanel becomes tabbed** (`Tabs`): **Chat · PR review · Analyze**. The priority stack
   (`AiPanel.tsx:114-142`) becomes default-tab selection instead of exclusive rendering: a
   selected PR opens the PR tab, an analyze run opens Analyze — but the user can always switch.
   "Analyze changes" gains a launcher inside the Analyze tab (works on the current project's
   changes); the existing Changes-view entry (`ChangesPanel.tsx:466-478`) stays as a shortcut
   but is promoted from bare icon to `IconButton`.
3. **Settings entries**: canonical affordances are the StatusBar gear, `Mod+,` and the palette.
   The other five become documented deep-links (they already pass a section — keep them; they
   are good UX), all routed through the one `openSettings()` they already use.
4. **Sub-navigation, one idiom per level**: view switching = TabBar pills (+`ActivePill`);
   sections within a panel = `Tabs`; the Editor rail stays as the documented exception
   (VS-Code-familiar), upgraded to `IconButton`s at 16px icons.
5. **Row actions**: `RowActions` in GitSection, ProjectRow, FileTree, CollectionTree; the two
   or three highest-frequency actions may remain as inline `IconButton`s (visible, not
   hover-gated) — e.g. stash apply, branch checkout.
6. **Back/forward**: keep `{view, projectId}` scope but *say so* — TitleBar chevron tooltips
   become "Previous view". Deep history (files, sections) is explicitly out of scope for this
   redesign (its cost is architectural, its benefit unproven here).

### II.6 Per-area redlines

Each row lists the concrete changes; primitives referenced from II.3. (`file:line` = current state.)

| # | Area | Redlines |
|---|---|---|
| 1 | `layout/sidebar/GitSection.tsx` (8 hover-reveals, 16px hit boxes at `:57`) | Rows get `RowActions` (rename/drop/view for stashes; merge/delete/detach for branches) + one inline `IconButton` for the primary action (apply stash / checkout). Icons 14px in 24px boxes. Section headers keep eyebrow style. |
| 2 | `layout/sidebar/ProjectRow.tsx` (6 reveals, `h-4 w-4` at `:163`) | Reveal-in-Finder / open-in-VS-Code / move-to-workspace fold into `RowActions`; expand chevron and new-branch become `IconButton sm`. |
| 3 | `layout/sidebar/PullRequestsSection.tsx` (`:261-280` icon-as-hit-target) | create/open/refresh become `IconButton sm`; connect flows get `Button secondary` with text (decide zone); state banners keep deep-links. |
| 4 | `git/ChangesPanel.tsx` (20px toolbar at `:466-478`) | Toolbar becomes `IconButton sm` row under `PanelHeader`; commit button becomes `Button primary` with text; AI-generate becomes `Sparkles`+text per dictionary. |
| 5 | `layout/TitleBar.tsx` (`:40-54`) | Window controls: i18n'd aria-labels; maximize loses `Square` (dictionary). Back/forward/AI-menu → `IconButton` with shortcut tooltips. |
| 6 | `settings/*` (all sections) | Decide-zone typography (`text-relaxed` body), `Button md` with text everywhere (no bare icons for destructive acts — `Trash2` + text), inputs with visible labels, focus rings. `ProvidersSection`/`SkillsSettings` get the same treatment as the worst offenders. |
| 7 | `api/RequestBuilder.tsx` (split-button `:843-868`) | Send cluster: `Button primary` (Send) + separated `IconButton` (send-and-download) with distinct tooltip; cancel-in-flight uses `Square` per dictionary (today `X` at `:838`). Panel tabs → `Tabs`. |
| 8 | `api/EnvironmentModal.tsx` + the other 5 API modals | Migrate to `Modal`; `p-1` icon buttons → `IconButton sm`; reveal/hide secret gains text state ("Visible") next to the eye icon. |
| 9 | `ai/AiPanel.tsx` + sections | `Tabs` (II.5), `PanelHeader`, action buttons → `Button`/`IconButton`; PrReviewPanel's disabled-state explanations move from `title` (`PrReviewPanel.tsx:180,363,550,564`) to `Tooltip` on a wrapper (tooltips on disabled controls work — the primitive anchors on a span). |
| 10 | `editor/EditorView.tsx` rail (`:519-549`) + `DebugPanel.tsx` toolbar | Rail icons 16px in 28px boxes with tooltips+shortcuts; Debug step icons get distinct glyphs and tooltips; both keep dense-zone sizing. |
| 11 | All 22 modal shells (list in audit) | Migrate to `Modal` — titles become real headings, every X labeled, focus trapped, scrims unified. |
| 12 | `layout/StatusBar.tsx` | Already the best-behaved toolbar (`hint()` pattern, `h-6 w-6`); upgrade boxes to 24px, keep as the reference example. |

### II.7 Accessibility checklist (leaves this redesign done, not aspirational)

Closed in phase D, each against evidence rather than an assertion.

- [x] **Every interactive element: visible `focus-visible` ring.** `index.css:157-160` defines
  `.cf-focusable`; `lib/ui/controlStyles.ts`'s `BASE` puts it on every `Button` and `IconButton`, so
  the ring is not something a call site can forget. The rows that are not primitives — picker
  results, workspace entries, the reorder handle — carry it explicitly. `.cf-focusable` and
  `.cf-interactive` stay outside any `@layer`: that is what makes them win over the focus outline
  and transition of the kit's `Button` underneath (`scripts/kit-controls-css.test.mjs`).
- [x] **Every icon-only control: tooltip + `aria-label`.** Structural, not audited: `IconButton`'s
  `label` is a required `TranslationKey` feeding both, so an unlabelled icon button does not compile.
  The audit's starting point was 19 controls a screen reader called "button".
- [x] **TitleBar window controls: i18n'd `aria-label`s** — `TitleBar.tsx:58-81`. These are also the
  one place a native `title` survives, and `ui-conventions.test.mjs` allows exactly that file.
- [x] **Modals: focus trap, labelled titles, Escape, focus restored.** `lib/useDialog.ts` +
  `common/Modal.tsx`, and `PickerModal` for the three search-first dialogs that have no heading
  because the field is the header.
  **Focus restoration was broken in every dialog with an autofocused field**, which is most of them,
  and only the live check found it: React applies `autoFocus` while committing the panel, before any
  effect runs, so `useFocusTrap` captured the dialog's own input as "what to go back to" and on close
  handed focus to a node it had just unmounted. A CDP trace of `focus()` showed
  `focus() -> Buscar ramas… [DETACHED]` and then `<body>`. It restores from a two-entry focus history
  now, which also gets nesting right — closing a dialog opened from inside another returns to the
  parent's control rather than to whatever opened the parent.
  **Native `<dialog>` was decided against, not deferred.** `showModal()` promotes the dialog into
  the top layer, above which the `createPortal` menus of `Select`, `ColorSwatchPicker`,
  `ChatModelPicker`, `CodeSnippetPanel` and `VariableInput` cannot render — and `Select` alone
  appears inside five modals. The gain over the current hooks is `inert` and top-layer stacking; the
  cost is rewriting the app's most-used primitive. Revisit only if those menus move to the popover
  API for their own reasons.
- [x] **Text contrast ≥4.5:1 in both themes.** `--cf-text-muted` passes on every surface: 5.22:1 on
  light `--cf-surface`, 4.72:1 on light `--cf-bg` (`#f3f3f8` since IV.13; 4.88:1 on the `#f7f7fb` it
  replaced), 5.77 / 5.21 / 6.28:1 dark.
  The pass also found what nobody had measured: **white on `--cf-accent` failed on six of the eight
  accent options in the light theme and on all eight in the dark**, 4.47:1 at best and 1.67:1 at
  worst. `--cf-accent-solid` / `--cf-accent-on-solid` split the accent's two jobs — ink and fill —
  and `state/accentStore.test.ts` holds every option to the floor. `ConfirmModal`'s filled
  destructive confirm (2.77:1 dark) became the system's `danger` variant.
  The status colours had the same shape of problem against a second variable: they are declared once
  while `codeThemes.applyThemeVars()` repaints the surface under them from any of 21 themes. Chosen
  against white they passed; against `tokyo-night-light`'s #e1e2e7 they measured 3.73–3.88:1. All
  three light shades dropped two steps, which clears every light theme with margin, and
  `scripts/theme-contrast.test.mjs` now checks each token against every theme's actual surface.
- [x] **All animation behind `prefers-reduced-motion`** — `index.css:170-174` for `.cf-interactive`,
  `:344` for the rest; `UpdateAlert` reads `useReducedMotion()` before it animates.
- [x] **Nothing colour-only.** PR state badges carry an icon and a label beside the tone
  (`PrReviewPanel.tsx` `PR_STATE_TONES`); toasts gained `role="alert"` / `role="status"`, so an error
  is announced rather than only tinted (on the kit since W3: an `alert` for an error, the viewport's
  polite live region for the rest — II.3).

**Open, and deliberately so** — one colour decision, a visual judgement rather than a correction:

1. **The accent as ink.** Accent-coloured text on a surface measures 2.43–4.53:1 on six of the eight
   options in the light theme (all eight pass in dark). Raising it means changing the colour the user
   picked from the palette, not a token behind it. The 2.0 chroma pass held lightness precisely so
   this would not get worse: the worst case, `cyan`, measures 2.43:1 before and after.

**Closed since**:

2. ~~**`--cf-danger` in the dark theme**~~, on the four themes whose "raised" surface is unusually
   light for a dark theme — `darcula` (#4e5254) at 2.86:1, then `nord`, `gruvbox-dark`, `dracula`.
   Settled by the 2.0 palette: neither neighbouring shade on Tailwind's scale worked (red-300 still
   missed `darcula` at 4.16:1, red-200 cleared at 5.46:1 but had turned pink), so the token is now a
   value between them, off the scale, clearing all eleven dark themes at 4.58:1 on the worst. The
   exemption list in `scripts/theme-contrast.test.mjs` is gone.

---

## Part III — Phased implementation

Each phase is one mergeable PR; the app stays fully functional after every merge. Verification
for every phase: `pnpm -C renderer typecheck && pnpm -C renderer test && pnpm -C renderer lint`,
plus a CDP visual smoke of the touched surfaces (screenshots, before/after, shared with the
operator). No CI: `ci-web` is switched off, so those three commands are the whole gate.

- **Phase A — tokens + primitives** (no consumer migrations).
  `@theme` tokens, focus/transition rules, dark-palette consolidation; `Button`, `IconButton`,
  `Tooltip`, `Modal`, `Tabs`, `PanelHeader`, `RowActions` with pure-logic tests (variant/size
  resolution, required-label typing, menu keyboard state machine) and a temporary showcase
  harness for CDP screenshots. **Decision gate with the operator**: tree row density (keep 24px
  vs 26px — touches both flatten libs) reviewed on before/after screenshots here.
- **Phase B — navigation + modal shells.** *(Done. Three things landed differently from the
  specification above, each for a reason found in the code — recorded here so II.5 is not read as
  the final word:)*
  - `WorkspaceMenu` is deleted, but its **workspace indicator moved to the StatusBar** rather than
    disappearing. Its trigger was the only place the active workspace was named, and
    `Sidebar.tsx` returns `null` when collapsed, so `Mod+B` left nowhere to read it. The status bar
    already shows project › branch and never collapses.
  - The API pill sits in **its own group behind a divider**, not appended to the three repo tabs.
    The `ScopeMarker` in front of them claims they follow the selected repository, and the API view
    does not — the divider keeps that claim true.
  - The AI panel's tabs use **manual activation**: its Analyze tab starts a Claude run on mount, so
    selection-following-focus would spend money on an arrow key. `Tabs` grew an `activation` prop
    and the `tabPanelProps` half of the ARIA pattern it was missing.
  - The modals that stayed hand-rolled are the ones a generic shell would damage: `ConfirmModal`
    (no heading by design), `SecretScanModal` (two exits), `ConflictResolveModal` (near-fullscreen
    Monaco), `StashDiffModal` (title is data), `SettingsView` (full screen, no scrim dismiss), the
    three pickers (`CommandPalette`, `FilePalette`, `BranchSwitcherModal`), `ActivityModal` (second
    chrome row) and `OpenPrLinkModal` (five states, nests another modal).
- **Phase C — area migrations.** Split into **five** PRs rather than the three or four sketched
  here, because measuring the areas showed two of them are far larger than the rest: `api/` is 29
  files and ~12,400 lines, `settings/` 24 files with 68 buttons and *two* `aria-label`s in the
  whole directory. The order is C1 layout+git → **C2a** API shell → **C2b** API panels and modals →
  **C3a** Settings → **C3b** AI panel sections → **C4** Editor+Debug+Graph. Each PR maps its area's
  `text-[Npx]` to tokens, replaces buttons with primitives, applies the redlines (II.6), and deletes
  the local copies the primitives absorb.
  - **C1's own typography was carried into C2a as "C1.1".** C1 migrated its controls but left 38
    `text-[Npx]` behind in the six files it touched. Deferring that to Phase D would have turned D
    into exactly the global find-and-replace §II.2 rules out.
  - **`scripts/ui-conventions.test.mjs` makes the migration enforceable.** It fails on a
    `text-[Npx]` or a `<button title=…>` in any file not on its exemption list, and every phase-C PR
    deletes its own entries. Without it, "migrated by area" is a promise; with it, it is CI.
  - **`StopSquare` (`lib/ui/icons.ts`) is now the only stop glyph.** The dictionary's entry is the
    *filled* square, and the fill was being hand-written in four files with one omission — so the
    finished glyph is exported instead of the rule.
  - **The send button's caret is gone** (C2a). It opened a menu containing exactly one item, which
    is the same shape `WorkspaceMenu` was deleted for; send-and-download is its own `IconButton`.
  - **`panelChrome.ts` graduated to `components/common/`** in C2a: `CARD` was being re-typed by hand
    five times outside `api/`.
  - **C2b finished `api/`**: the 23 files it names are exactly the `api/…` entries the guard was
    exempting, so the directory now holds no `text-[Npx]` and no native `title`. It also deleted
    `ApiModal`'s `@deprecated` `PrimaryButton`/`GhostButton` and their 43 callers, and folded three
    identical eye-toggles into `api/RevealToggle.tsx` plus two identical eyebrow labels into
    `api/LabeledField.tsx`.
  - **The reveal toggle names the action, not the state.** §II.6 row 8 asked for "Visible" beside the
    eye; it says "Show value"/"Hide value" instead, because that string is the button's accessible
    name and a button's name has to describe what pressing it does.
  - **`CollectionTree`'s "…" did not become `RowActions`.** It opens the same menu the row's
    right-click opens, and building a second one for the button alone is how the two drift apart. The
    button became a permanent 24px `IconButton`, and `ContextMenu` grew arrow/Home/End/Enter handling
    from `lib/ui/menuNavigation.ts` — which fixes the right-click path and `ApiSidebar`'s overflow
    menu at the same time.
  - **`BodyPanel`'s mode selector stays a radiogroup.** Real `<input type="radio">`s already give
    arrow navigation and the right semantics; turning them into `Tabs` would trade that for
    consistency alone. Only the hit target and the type scale changed.
  - **Deferred, and named here so it is not mistaken for an oversight**: `RunnerModal`'s drag handle
    (`:727`) is pointer-only, so a collection's run order cannot be reordered by keyboard. That is a
    behaviour to add, not a control to migrate — it belongs to the II.7 pass.
  - **C3a emptied `settings/`.** 206 `text-[Npx]` plus 21 `text-sm`, 68 raw buttons and *two*
    `aria-label`s in the whole directory. Five local stand-ins for the primitives went with it:
    `btnPrimary`/`btnOutline` (and the same class string re-typed without the constant in two more
    files), `HEADER_BUTTON`, `RunAction` — an `IconButton` written by hand, down to the 24px box —
    `MarkButton`, and `inputClass` with its three literal copies.
  - **The guard now catches `text-sm` too.** It only ever looked for `text-[Npx]`, so a component
    could still pick its own size through Tailwind's own scale — and 21 of the app's 25 uses were in
    Settings, i.e. the loophole was load-bearing. The four outside it were fixed in the same change.
  - **`settings/Field.tsx` is where a label reaches its control.** Settings had **zero** `htmlFor`
    against 23 inputs; four labels sat as siblings of their input and named nothing, and about twenty
    inputs had only a placeholder, which stops being a name the moment you type. `Field` takes a
    function child so the id can reach the control without `cloneElement` guessing which descendant
    is the input.
  - **Destructive controls split by weight, not by rule.** §II.6 row 6 asks for `Trash2` + text; a
    row among twenty rows gets a labelled 24px `IconButton` instead, and the screen's own destructive
    action (purge every saved review, reset all app data, disconnect the account) carries text. The
    unnamed ones — four `Trash2` and one `X` — had no accessible name at all.
  - **`ThemeSettings`' `Panel` was *not* folded into `GroupCard`,** contrary to the phase plan.
    `GroupCard` is the top-level card (icon chip, `p-4`, subtitle) and the theme picker nests `Panel`
    three deep, where that padding compounds into a wall — and `Panel` carries a right-aligned
    summary so a folded row still shows what is selected. Two disclosure shapes, at two depths.
  - **`ColorSwatchPicker` was fixed here rather than in Phase D**: the CDP sweep found it was the
    last sub-24px control in Settings and its only label was a hex string. The dot stays 14px; the
    button around it is now 24 and says the colour's name.
  - **C3b emptied `ai/`** — 88 pixel sizes, 37 raw buttons, *one* `aria-label` in thirteen files.
    `PrReviewPanel` alone held ten native `title`s, the ones that explain why a control is
    unavailable; they are `Button`'s `tooltip` now, which anchors on a wrapping span because a
    disabled button fires no pointer events of its own.
  - **`ControlVariant` grew `success` and `warning`.** The three PR decision buttons carry their
    outcome in colour, and `PrActionButton` was spelling that out in a local `PR_ACTION_TONES` map
    with a comment about Tailwind never generating an interpolated `--cf-${tone}`. The variants live
    with the others now, and `controlStyles.test.ts` covers them because it enumerates the union.
    `PrActionButton` survives as a thin `Button` wrapper: what it adds is the layout, including the
    container query that drops the three labels below ~300px.
  - `ActivityModal` and `ChatModelPicker` kept their shells and their portal menu, as Phase B and the
    `Modal` doc-comment already decided; their *contents* migrated.
  - `ReviewSettings` and `SddSettings` became `Tabs` (their `TABS` arrays were already `TabOption`
    shaped). `SettingsView`'s nav did not: twelve sections in two labelled groups, vertical — a flat
    horizontal strip cannot express that, and a list of buttons that swaps a pane is a correct
    pattern on its own. Theme mode, tree density and language are choices rather than tabs, so they
    stayed buttons and gained the `aria-pressed` none of them reported.
  - **C4 closed phase C.** Editor, Debug, Graph, the four git modals and the terminal dock — and the
    git modals were included even though the phase plan named only Graph, because leaving them would
    have sent phase D back into an area phase C had otherwise finished.
  - **The editor rail reads its chords instead of carrying them.** Its tooltips said
    `" (Ctrl+Shift+F)"` as a hardcoded suffix, which a rebind — or an edit to `EDITOR_RESERVED` —
    would have left lying with nothing failing. `lib/shortcuts.ts` gained `reservedChordFor`, the
    reverse of the `reservedBy` that already existed, with a test asserting the two are inverses;
    `IconButton` gained `shortcutLabel` for chords Monaco owns and that therefore have no
    `ShortcutId`. `EditorPane`'s snapshot and split buttons read theirs the same way.
  - **`Toggle` in `CodeSnapModal` stayed local.** Two of its three uses render something that is not
    a lucide icon at all — three dots for the window controls, a letter for the path — and
    `IconButton` renders exactly one glyph by contract.
  - `EditorTabs` and `TerminalDock` were the app's last hover-only reveals. Neither became `Tabs`:
    they are document tabs, closable and dirty-able, not the single-panel ARIA switch. The unsaved
    dot and the close button are two marks now, both always there, as in `RequestTabs`.
  - **What phase D inherits is exactly the primitives and the layout modals** — `common/` (6 files)
    and `layout/` (11) — because every feature directory is off the guard's lists.
- **Phase D — polish + sweep. Done; this closes the redesign.**
  - **The guard has no exemption list.** `PIXEL_TEXT_PENDING` is deleted: the type-scale rule holds
    across every component with no exceptions, so a new `text-[13px]` or `text-sm` anywhere fails CI.
    `NATIVE_TITLE_PENDING` became `NATIVE_TITLE_ALLOWED` with one entry — `TitleBar`, which is the
    OS's own chrome keeping the OS's own tooltip, a reason rather than a backlog.
  - **`PickerModal` is new, and replaced a plan that could not work.** Phase D was to make
    `BranchSwitcherModal` a `Modal`; it cannot be one. `Modal` opens with an `<h2>` from its title,
    and the branch switcher has no heading — the search field *is* the header and the dialog's name
    is what you are searching for. The command palette and "go to file" are the same shape, and the
    three copies had drifted into three widths, two top offsets and two surface tokens.
  - **`Sidebar`'s three header buttons were the app's last sub-24px controls** — 20px boxes named
    only by a native `title`, which is a tooltip and not an accessible name.
  - **The accent was doing two jobs with one token.** See §II.7: white on `--cf-accent` failed AA on
    six of eight options in light and all eight in dark. `--cf-accent-solid` /
    `--cf-accent-on-solid` separate the fill from the ink, and a test holds the palette to the floor.
  - **`RunnerModal` can be reordered without a mouse.** Its handle was a `<span>` with
    `onPointerDown`; the reorder logic moved to `lib/ui/reorder.ts` — a pure function in a `.tsx` is
    untestable by construction here — where `moveBy` is defined in terms of the drag's `moveTo` so
    the two inputs cannot disagree.
  - `ChangesPanel` imports `CARD` instead of re-typing it, closing §II.4. `PrReviewPanel`'s
    hand-filled `Square` became `StopSquare`, closing the icon dictionary. `showcase.html`,
    `src/showcase.tsx` and `components/dev/` are deleted — the gallery existed to review the
    primitives while they were being built.
  - Transition defaults and `prefers-reduced-motion` were already landed in phase A
    (`index.css:148-174`), and `api/panelChrome.ts` had already graduated to `common/`; neither
    needed phase D.

**Traceability**: every audit finding in Part I maps to a remedy — controls→II.3+C,
typography→II.2+C, focus/transitions→II.2+A, chrome schism→II.4+D, navigation→II.5+B,
icon polysemy→II.3 dictionary+D, hover-only→RowActions+C, a11y→II.7+all.

**Open questions for the operator** — all three answered in phase A, on real screenshots:
1. **Tree row density**: neither. It became a setting (`state/densityStore.ts`, `lib/ui/density.ts`),
   because the answer differs per user and per screen.
2. **Mono font**: bundled — `@fontsource-variable/jetbrains-mono`, imported in `main.tsx`.
3. **Inter**: bundled the same way, so rendering no longer depends on what the OS happens to have.

---

## Part IV — Information architecture (2026-12, against 3.10.0)

Parts I–III fixed *how* controls look and behave. This part is about *where things are and what they
are called*: the navigation had grown from four views to nine (schema, diagrams, code map, work
items, Archify views inside two of them) and was still arranged by the rule that fitted four.

### IV.1 Diagnosis

| # | Finding | Where |
|---|---|---|
| 1 | **The sidebar grouped by scope, not by purpose.** "Repository" held the commit graph *and* the schema designer, diagrams and code map, because all are `repo`-scoped. True of their files, no help finding them; "Tools" held the API client alone. | `lib/modules.ts`, `NavigationSidebar.tsx` (before) |
| 2 | **A machine-wide list lived inside one repository's dialog.** Database connections are scoped to neither a project nor a workspace (`03-storage.md`), yet defining, testing and deleting them was only possible inside Schema → Import. | `dbml/DbConnectionPanel.tsx` (deleted) |
| 3 | **Review had no home.** Starting one: the header's AI menu, the AI panel's tabs, or the PR list. Reading an old one: Settings → PR review → Memory, across the whole workspace. | `CommandHeader.tsx`, `AiPanel.tsx`, `ReviewMemoriesSettings.tsx` |
| 4 | **Two hand-kept lists of settings had drifted.** The command bar's had another order and no Requirements — the section every "install it" notice points at. | `CommandPalette.tsx` (before) |
| 5 | **Updates were buried** in General, between the language picker and "quit". | `GeneralSettings.tsx` (before) |
| 6 | **Two doors to the API client's settings**: a modal from the API view *and* the Settings section, the same `ApiSettingsBody` in both. | `ApiView.tsx`, `ApiSidebar.tsx` (before) |
| 7 | **Leftover names**: module labels under `tabbar.*` for a tab bar deleted in phase B. | `translations.ts` (before) |
| 8 | **The hover wash had drifted to seven opacities** (0.02–0.08) in 62 hand-written `bg-black/[…]` + `dark:bg-white/[…]` pairs; one row used the opacity token *as a colour* and painted nothing. | 39 files; `codemap/map/MapPanel.tsx` |

### IV.2 Patterns borrowed, and from where

Patterns common to the tools a developer already has open, rather than any one product's look:

- **Group the navigation by what a section is for** (editor activity bars, issue trackers' sidebars),
  and put the *context* in the heading — "Code · api-core" — so the scope reads without a legend.
- **Connections are a global list, separate from projects** (database clients): you point many
  projects at the same staging database. Hence Tools → DB connections.
- **API collections belong to a workspace, not to a folder** (API clients with workspaces): one
  service is called from several repositories. Some clients store collections as files in the repo;
  considered and not taken — see IV.4.
- **Command palettes are derived from the registry**, never hand-kept — the rule `lib/modules.ts`
  already followed for views and `lib/settingsSections.ts` now follows for settings.
- **Numbered shortcuts are bound by id, not position**, so reordering a sidebar moves no muscle
  memory (`shortcuts.ts` already did this; the registry reorder below relies on it).

### IV.3 What changed

| Change | Files | Spec |
|---|---|---|
| Navigation in three headings — **Code** (graph, changes, reviews, editor, work items), **Design** (schema, diagrams, code map), **Tools** (API, DB connections). Code and Design name the project they follow; Tools names nothing, because "global" would be false for the API client (per workspace). `AppModule.group` is separate from `scope`, which still decides what reloads on a repo switch. | `lib/modules.ts`, `NavigationSidebar.tsx` | — |
| **Tools → DB connections** (`dbconnections`, scope `app`: usable with nothing open). The importer keeps a picker and a "Manage connections" link. | `dbconn/DbConnectionsView.tsx`, `dbml/DbConnectionPicker.tsx`, `lib/dbml/drivers.ts` | `15-dbml.md` DBML-023 |
| **Code → Reviews**: the open repository's saved reviews, and buttons that start a PR review or an analysis *in the AI panel* (which stays where reviews run, per phase B). The header's AI menu gains "Open reviews". | `review/ReviewsView.tsx`, `ReviewMemoriesSettings.tsx` (`projectId`), `CommandHeader.tsx` | `09-workspace-scoped.md` |
| Settings sections declared once; the command bar and the nav both read it. Updates get their own section. | `lib/settingsSections.ts`, `SettingsView.tsx`, `CommandPalette.tsx` | — |
| One door to the API client's settings: the Settings section. | `ApiView.tsx`, `ApiSidebar.tsx`, `apiModalStore.ts`, `api/ApiSettings.tsx` | — |
| `tabbar.<module>` → `nav.module.<module>`. | `translations.ts` | — |
| `hover:bg-overlay-hover`, a utility over `--cf-overlay-hover`; files this pass touched migrated, the rest listed as a **backlog** in `scripts/ui-conventions.test.mjs` that may only shrink. | `index.css`, `scripts/ui-conventions.*` | — |

### IV.4 Decisions the operator made

- **Schemas, diagrams and Archify documents stay files in the repository** — they already were, so
  they follow the selected repository with no change in storage. Only their place in the navigation
  moved (Design).
- **The API client stays per workspace** (collections, environments, history, cookies), as
  `03-storage.md` argues: one service, several repositories. Collections-as-files was weighed and not
  taken — a storage rewrite and merge conflicts, for a benefit nobody asked for.
- **Database connections stay global** to the machine; only their management moved, to Tools.

### IV.5 Where this pass departed from its own plan

- **The per-workspace git identities and ticket accounts stayed in the global group.** The plan
  moved them under "Workspace — {name}". Reading them showed why not: each lists *one row per
  workspace*, an overview of all of them, while that group means "the active workspace only".
- **The AI menu kept its actions.** The plan cut it down to chat plus a link; "review the selected
  PR" and "review from a link" are working shortcuts, so the link was added instead.
- **No global find-and-replace of the hover wash** (§II.2): the backlog ratchet above, as the type
  scale had until phase D.

### IV.6 Still open

- ~~`lib/i18n/translations.ts` held both locales in 4 400+ lines~~ — split after 3.11.0 into
  `en.ts` and `es.ts`; `es.ts` is `satisfies Record<keyof typeof en, string>`, so a missing or
  extra Spanish key is now a type error, and the parity test reads the two files.
- ~~The API client's largest components and `DbmlCanvas` (900+ lines each)~~ — split along their
  own seams after 3.11.0: the pure halves moved to `lib/api/` (`requestEditor.ts`, `runner.ts`,
  `collectionTree.ts`, each now tested), the Auth tab's JWT and OAuth 2 forms to `api/auth/`, the
  tree's rows, menu and badge to their own files, and the schema card's parts to
  `dbml/TableCardParts.tsx`. What is left in each file is the component that owns the state.
- **Archify has no entry of its own**: it lives inside Diagrams and Code map. Fine while it is a way
  of drawing; revisit if it grows views that are neither.
- ~~Settings is a fixed 880×640 modal with fifteen sections~~ — a page in the main area since the
  change after 3.11.0. It takes the place of the context panel and the active view, which are hidden
  rather than unmounted, so closing it (Back, Escape, or any view in the navigation) lands on the
  view exactly as it was; the terminal and the AI panel stay put. The search box, focused on open,
  matches the section names and the labels each section declares as `keywords` in
  `lib/settingsSections.ts`, folding case and accents, and lists the matching setting under its
  section. It finds the section, not the control inside it — scrolling to the control would mean
  marking up all fifteen panels, and was left out on purpose.
- ~~The hover backlog (33 files)~~ — migrated right after 3.11.0, in one change at the operator's
  request: every pair became `hover:bg-overlay-hover` and the test lost its exemption list.
  Low-opacity rows (0.02/0.03) now wash at the shared 0.05, and the wash follows the row's text
  colour (`currentColor`), so muted rows wash a little softer and accent-coloured links a little
  tinted. `WindowControls.tsx` keeps its `hover:bg-black/10`: the caption buttons copy the OS.
- ~~The React lint backlog~~ — cleared in the same change, except one group. Refs read by
  once-bound handlers go through `useLatestRef`; state that only followed a prop is reset during
  render instead of in an effect, so no frame is drawn with the stale value (the runner's order,
  the variable menu's highlight, the debugger's program). Component files export only components.
  **Left on purpose:** the 24 `set-state-in-effect` warnings that are a fetch keyed on the
  workspace, repo or commit — clearing the old data before loading the new is the pattern, and
  removing it means a data-loading layer this renderer does not have. They are the only warnings
  left: the four strays went in the next change — `ErrorBoundary` resets through
  `getDerivedStateFromProps`, `Monaco`/`OnMount` are typed from the bundled module (they had been
  `any` since monaco-editor 0.58 dropped the path `@monaco-editor/react` points at), and the
  sandbox's `new Function` and TanStack's virtualizer carry a disable with the reason.

### IV.7 The shell after 3.12.0: search on top, a status bar, a rail, colour

At the operator's request, four changes to the shell, after looking at how current desktop tools
lay theirs out (VS Code's 2026 modern UI, Zed's docks and status bar).

- **The top strip holds search and nothing else.** The 48px Command Header had become three zones
  fighting for one band — context, the search box, a dozen actions — and search, the one control
  you type into, was squeezed between them. `CommandHeader.tsx` is now a strip — 48px on macOS, where the traffic lights fix the height, 40px on Windows — with the
  macOS traffic-light spacer, the command bar centred, and the Windows caption buttons; the empty
  space either side of the search box is what drags the window.
- **A status bar is back** (`StatusBar.tsx`), full width under every column: back/forward and the
  workspace, project and branch pills on the left; fetch/pull/push, the AI actions menu, the
  context-panel, terminal and AI-panel toggles, Settings and the usage pill on the right. Its menus
  open upward. It reverses the 2.0 decision to drop the bottom bar: that decision bought one band
  instead of three, and this keeps it at two thin ones with each job in one place. The usage pill,
  which had floated in the corner because there was no bar (USAGE-010), is one of its items.
- **The navigation is a fixed 72px rail** with a short word under each icon (`shortLabelKey` in
  `lib/modules.ts`, held to ten characters in both languages by `modules.test.ts`). The old list
  toggled between 48px of bare icons — unreadable without hovering — and 208px of labels that cost
  a quarter of a laptop screen; one width that is legible leaves nothing to toggle, so the toggle,
  `navRailCollapsed` and the rail's footer are gone. The full name is each button's accessible
  name and tooltip; the followed project is part of each group's accessible name.
- **Colour per group.** Code is teal, Design fuchsia, Tools orange (`--cf-group-*`), worn by the
  icons and the active pill; Home keeps the accent. Each is held to 3:1 on every code theme's
  surfaces by `theme-contrast.test.mjs`. The frame — top strip and status bar — is the theme's
  background with 7% of the accent (`--cf-chrome-bg`) instead of the fixed three-stop gradient,
  which no code theme repainted and so clashed with every theme but the default. Four module
  icons changed so each glyph keeps one meaning (II.3's dictionary).

The Changes panel gained folder and multi-selection staging in the same change (04-git.md
GIT-040/041).

### IV.8 The shell after 3.41.1: the repositories in the column, the sections above the view

At the operator's request. The list of repositories lived in the context panel, which four views
have (graph, changes, reviews, editor); from the agents view, the diagram, the code map or the API
client, switching repository meant the status bar's pill or leaving the view. With agent consoles
open on several repositories at once that switch became the most frequent move in the app, and the
one place it was awkward.

Three arrangements were drawn for the operator, who chose the third: one labelled column holding
the repositories with the open one's sections under them; a column of repositories beside the rail
of IV.7; and **the repositories in the column, the open one's sections as a row above the view**.

- **The column lists what does not change with the repository** (`NavigationSidebar.tsx`): Home,
  the active workspace's repositories, and the tools — agents, API client, database connections —
  pinned to the bottom, with the list scrolling by itself so no entry moves when a repository is
  added. It is on screen in every view, Settings included, 200px wide and resizable from 168 to 320
  (`navWidth`): the workspaces it was sized against hold ten and seven repositories with names of
  up to 31 characters, which initials or a word under an icon cannot tell apart. It reverses the
  72px rail of IV.7 on purpose — that rail said in a word what its icons already did; this column
  carries names, which need the width.
- **A repository's sections are a row above the view** (`ModuleTabs.tsx`): Code, then Design, with
  the group colours of IV.7 and the short word of `shortLabelKey`. Drawn in every view while a
  project is open, with none marked when the view is Home or a tool, so "from a console to the
  changes of the repository it worked in" is two clicks: the repository, then Changes. Under 760px
  of row the tabs that are not open fall back to their icon and the open one keeps its word (a
  container query; the eight measure 688px in English and 712px in Spanish), and a row narrower
  than its icons scrolls. The row spans the context panel and the
  view, which is what lets it fit beside an open AI panel on a laptop.
- **Picking a repository does not change the view** (`ProjectRow.tsx`) — except on Home, the screen
  for choosing one, where it opens the repository's graph as Home's own cards do.
- **Two marks, two meanings.** The open repository wears the accent wash; the view on screen wears
  the sliding pill in its group's colour, in the column for Home and the tools and in the row for
  a section. The column and the row each have their own `layoutId`.
- **The context panel is the open repository's contents only** (`RepoNavigator.tsx`,
  `RepoDetails.tsx`): branches, remotes, stashes, unpushed commits, pull requests, under the
  repository's name, with the local branches open from the start. The row's actions — reveal in
  the file manager, VS Code, move to a workspace, fetch on opening — are the menu of its row in
  the column; adding, cloning and reviewing a pull request from its link sit above the list.
  Since IV.14 it is a column of its own only in the graph and Reviews; Changes and the editor show
  the same contents as a panel of their own side column.
- **A repository says when an agent is waiting in it**: the count of its consoles that want the
  person, beside its name and in its accessible name (`22-agent-terminals.md` AGT-012).

Unchanged: the registry (`lib/modules.ts`) and its order, which is still the order
`Mod+Alt+←/→` walks; every shortcut; the status bar's pills; Home; the command bar.
**Checked** in the server-mode build, in Chrome, with a throwaway workspace of eleven projects: a
switch from the agents view that stays there, the row with and without a marked tab, a plain
folder's row without the history sections, Settings hiding the row, the row's menu, the column
resized, and the row in both languages either side of 760px. The same build in a `WKWebView`, the
engine the application runs on: the column, the row, its collapse under 760px and the row's menu
draw and answer the same. **Not checked**: Windows.

### IV.9 Cohesion, after a review of the renderer (2026-12-08, against 3.46.0)

A frontend agent reviewed the renderer and proposed three phases. Every claim was checked against
the code: all were true but one, a mention of the work items view, removed in 3.46.0. The person
chose to apply all three, one change each, and to release them together. This is the first.

- **One defect.** The agent board's columns were `bg-[var(--cf-overlay-hover)]`. That step is an
  opacity (`0.05`), so the rule was invalid and painted nothing. They now use `bg-overlay-hover`,
  and `scripts/ui-conventions.test.mjs` refuses any overlay step used as a colour.
- **Every view wears `CARD`.** Agents, Schema, Diagrams and the code map were the four left flush
  against the ambient background, against §II.4's closing rule. EditorPane still writes the chrome
  out, and its comment now says why: a focused group's border wears the accent, and `CARD` fixes
  the border colour.
- **One header height, h-9.** That is `PanelHeader`'s height, which its own comment already named
  as the rule. It replaces the h-8 of the terminal dock, the h-10 of Agents and the h-11 of
  Settings, and the padding-sized bars of Diagrams, Changes and a Graph commit's file.
- **The context-panel toggle says when there is none** (`lib/contextPanels.ts`, `hasContextPanel`).
  Six views have no context column (Home, Schema, Diagrams, the code map, Agents, DB connections).
  There the toggle is dimmed, unpressed, does nothing, and its tooltip says "This view has no
  context panel". It is `aria-disabled` rather than `disabled`, because a disabled button gets no
  pointer events and its tooltip would never show.
- **Motion.**
  - One `MotionConfig reducedMotion="user"` wraps the app. With Reduce Motion on, motion 14.14
    skips its positional keys, `width` and `height` among them, so the AI panel and the dock stop
    sliding and only fade. They were the two components without `useReducedMotion`.
  - Modal and PickerModal enter with `@starting-style`: the scrim fades in, the panel fades in from
    4px higher at 98.5% scale over 140ms, and the scrim blurs what it covers by 2px. Reduce Motion
    keeps the fade. Measured in Chrome: opacity 0 → 1 in about 140ms.
- **The AI actions menu closes on Escape**, like WorkspaceMenu and the usage popover.
- **Scrollbars.** The gutter is 8px with a 4px thumb drawn inside a transparent border. The thumb
  turns the muted text colour under the pointer. Only the `-webkit-` pseudo-elements are used:
  Chromium (WebView2) ignores them once `scrollbar-width` or `scrollbar-color` is set.
- **Tab strips fade where tabs go on.** This covers the module row, the editor's tabs and the API
  client's tabs (`lib/ui/scrollFades.ts`, `.cf-scroll-fades`).
  - The module row scrolls inside its card, so the fade does not fade the card's border.
  - Measured with the row squeezed to 140px: at the start only the end fades, in the middle both
    ends fade, and at the end only the start fades.
- **`EmptyState` takes an action**, used four times:
  - "New agent" in Agents;
  - "New schema" in Schema;
  - "New diagram" in Diagrams;
  - "Home" where a repository is needed and none is open. Adding a repository already has two
    handlers, and Home holds both.
- **`ResizeHandle` is a window splitter**: `role="separator"`, an orientation, its size and bounds,
  and focusable. The arrow keys move it 16px (64px with Shift), with `invert` flipping them as it
  flips a drag, and Home and End go to the bounds (`lib/ui/resizeKeys.ts`). Under the pointer or
  the keyboard the hairline becomes a pill.

**Checked** in the server-mode build in Chrome, in the dark and light themes, against a throwaway
workspace:
- the four cards and their empty states;
- the board's columns, now painted;
- the dimmed toggle and its tooltip;
- Settings' and the dock's headers;
- the modal's entrance, sampled each frame;
- Escape on the AI actions menu;
- the AI panel's separator moved from the keyboard;
- the editor with no CSP violation.

**Not checked**: Reduce Motion (Chrome under automation cannot emulate it; it rests on motion's
source), the native `WKWebView` window (the scrollbars, the blur, `@starting-style`), Windows.

### IV.10 Navigation, the second phase of that review (2026-12-08, against 3.46.0)

- **The command palette is walked from the keyboard** (`lib/ui/listKeys.ts`,
  `lib/ui/useListNavigation.ts`).
  - ↑ and ↓ move a highlighted row and wrap round the ends; ⌘↑ and ⌘↓ (Ctrl elsewhere) go to the
    first and last rows. Enter opens the highlighted row: it used to open the first match whatever
    the arrows had reached, because the arrows did nothing.
  - Home and End stay with the field: the caret is in it, and that is what those keys do there.
  - "Go to file" had the same keys written inline; both now share the one copy.
  - The pointer moves the highlight too, so the mouse and the keys never disagree on the row.
- **The scopes are chips under the field**: All, `>` Commands, `@` Files, `#` Branches. The scope in
  force is marked, and a click swaps the prefix and keeps what was typed after it. A scope only a
  shortcut opens (workspaces, repositories) gets a chip while it is in force. The chips keep the
  focus in the field, so the arrows still work after a click.
- **A row shows its shortcut** at its end: the views (`⌘0`–`⌘6`), the AI panel, the terminal and
  reviewing a pull request from its link. It reads the binding in force, so a rebind shows at once.
- **An empty field opens on "Recent"**: the last five rows picked, for this session only
  (`uiStore.paletteRecent`). A row listed there leaves its own group, so the arrows never pass it
  twice. A footer names the keys.
- **The navigation column folds to a 52px rail** (`layoutStore.navCollapsed`, the setting
  `layout_nav_collapsed`). The fold is a button at the foot of the column, or `⌘⌥B`
  (`panel.nav`, rebindable).
  - Folded, the rail keeps Home, the repositories and the tools as icons. Each repository keeps its
    colour, and its name is in its tooltip and accessible name.
  - A count becomes a dot; the number stays in the accessible name.
  - The rail drops the list's heading, its actions, its row menus and the resize handle. Those are
    in the command bar, on Home and in the unfolded column.
- **The list's heading is the workspace's name**, in its colour, and a click opens the palette on
  the workspaces. Creating a workspace stays in the status bar's menu, the one place for it. That
  menu stays there because it opens upwards, and a second copy at the top of the column would be
  two controls for one thing.
- **Past six repositories the list gets a filter** by name. Escape clears it, and it only applies
  while it shows.
- **The open repository shows its branch** under its name.
- **The two marks of IV.8 stand.** The review proposed giving the open repository the views' pill.
  That would merge the two meanings IV.8 separated: the accent wash for the repository, the pill for
  the view on screen.
- **"Review a pull request from its link" left the list's heading.** It is in the AI actions menu,
  the command bar, Home's quick actions and a shortcut. IV.8's "above the list" is superseded.
- **The sections row starts with the open repository's name**, in its folder colour. A click lists
  the workspace's other repositories; the full path is in its tooltip. With the column folded it is
  the one place on screen the name is written in full. Under 760px of row it keeps only the folder.
- **The editor's rail folds its side column** (`components/editor/sidePanel.ts`). Pressing the
  button of the panel on screen folds it, as in VS Code; pressing any button opens it on that panel.
  The column remembers what it held, for the session.
- **A fix found on the way.** "Go to file" gave a file at the repository's root its own name less a
  letter as its directory (`README.m` beside `README.md`). The slice had no floor at zero.

**Checked** in the server-mode build in Chrome, light theme, against a throwaway workspace of seven
repositories:
- the heading, the filter narrowing to one repository and Escape restoring the list;
- the branch under the open repository;
- the fold to 52px, with tooltips naming each repository, and the unfold back to 200px;
- the repository's name at the start of the sections row;
- the palette's chips, its shortcuts and footer, the arrows, Enter on the third row opening Changes,
  Changes listed under Recent on the next opening, and ⌘↓ reaching the last row;
- the editor's column folded and unfolded from its rail;
- "Go to file" moved with the arrows;
- Monaco open with no CSP violation.

**Not checked**: the dark theme (Phase 1 checked the tokens these reuse), `⌘⌥B` in the native
window (WKWebView may hand ⌥ combinations to the menu first), Windows.

### IV.11 The shell and Home, the third phase of that review (2026-12-08, against 3.46.0)

- **◀ ▶ and the panel toggles stay in the status bar.** The review proposed moving them up beside
  the search box, and marked that optional. The person kept IV.7: the search box stays alone and
  centred, with the empty band either side for dragging the window.
- **Back and forward remember two places inside a view** (`state/navigationStore.ts`, `NavEntry`):
  the Settings section open over the view, and whether the agents view showed its consoles or its
  board.
  - Each change of either is a step. Before, ◀ from the board skipped the consoles and went to the
    view before the agents.
  - The agents mode counts only in the agents view, so a task's notification switching it from
    elsewhere is no step.
  - `goHistory` reopens Settings after the view, because opening a view closes Settings.
- **Home's quick actions card is gone.** Two of its four buttons repeated the recent repositories'
  card just above it: add and clone. The other two, a new request and reviewing a pull request from
  its link, are in the page's header.
- **Its place went to the agents** (`components/home/homeAgents.ts`).
  - The card lists the running consoles, those that want the person first, then the view's own
    order.
  - Each row shows the console's repository and the name of its state, as the agents view words it.
  - A click opens the agents view on that console.
  - The tasks in progress and to review are a button in the card's header that opens the board.
  - With nothing running, the card says so and offers a new agent.
- **A recent repository says how many consoles run in it**, in the accent when one of them is
  waiting; the tooltip says how many wait. The open repository also shows its branch: the repository
  store holds the open one's branches only.

**Checked** in the server-mode build in Chrome, light theme, against a throwaway workspace:
- Home with no console (the empty card and its action), then with a shell console: the row with its
  repository and state, and the repository's branch and console count.
- The two header actions.
- ◀ walking Settings' General → Settings' Appearance → the board → the consoles.
- The editor with no CSP violation.

**Not checked**: a task in progress on Home, which only a running turn makes (the tests cover the
button); the dark theme; the native window; Windows.

### IV.12 A repository is removed from its own row (2026-12-08, against 3.47.0)

A repository whose folder was deleted stayed in the navigation column, and its row's "⋯" menu could
not remove it: only Settings → Projects could. The row's menu now ends, below a separator and in the
danger colour, with **Remove project**. It asks the same question Settings does ("nothing is deleted
from disk") and runs the same `delete_project`; removing the open repository leaves none open.

### IV.13 Reviews that start where they say, and a calmer light theme (2026-12-08, against 3.47.0)

Another agent proposed four changes. Each claim it made was checked against the code first.

- One claim was wrong: the loose 🔗 in the PROJECTS header had already gone in IV.10.
- One premise was half right: CoraFlow Light's page was never `#ffffff`. Its cards and raised
  elements were the same white, though, so a card's regions did not read as regions.

What changed:

- **Change analysis never starts by itself.**
  - Opening the AI panel's Analysis tab used to start a Claude run whenever the tree had
    uncommitted changes. That spent a review on a glance.
  - Now the tab shows the controls and an **Analyze** button.
  - A button that says "analyze" asks for the run explicitly (`ReviewIntent.run`, read once by
    `takeRunRequest`). Those buttons are the one above the Changes list and the one in Reviews.
- **"Review a PR" never lands on a dead tab.**
  - With no PR picked, the Reviews view's button opens *Review a PR from its link* instead. With one
    picked, it opens its review as before.
  - The AI panel's PR tab, reached with none, shows an empty state that says so and offers the link.
    It used to show the chat under a greyed tab.
- **Reviews lists the repository's open pull requests** (drafts after them) above the saved reviews.
  - Picking one opens its review in the panel.
  - The list is `prStore`'s, the same one the repository column keeps in a folded section, so both
    show the same PRs.
  - A repository not linked to a host says why there is no list.
- **The panel's tabs fit.**
  - They read Chat / Analysis / PR, with the full names as tooltips.
  - A label that still does not fit is cut with an ellipsis rather than broken onto a second line
    that the 28 px button could not show.
  - Analysis wears `ScanSearch`, no longer the Reviews view's shield.
- **CoraFlow Light has three steps**, as Dark has: page `#f3f3f8`, card `#ffffff`, raised `#f8f8fb`.
- **The ambient background can be turned off** in Settings → Appearance (`ui_ambient_bg`).
  - It stays on by default: II.4 stands.
  - Off, the panels sit on the plain page colour.

Kept on purpose:

- **The coloured navigation icons (IV.7).** Neutral icons at rest were proposed. That is taste, and
  it reverses a recorded decision.
- **The status bar's ⚡ AI actions.** Only its first item repeats ✨. Its *Review a PR from its link*
  has no other visible entry.
- **No new "Dim" theme.** GitHub Dark and Nord already sit between the two.

### IV.14 One side column per view, and a menu in the editor's tree (2026-12-10, against 3.50.0)

Asked for by the operator: picking a repository opened its column of branches, remotes and stashes,
and Changes and the editor each added a column of their own beside it — three columns before the
content, counting the navigation, in the two views that want the width most. VS Code and GitKraken
answer the same problem with one side column whose contents an activity rail switches.

What changed:

- **Changes and the editor have one side column** (`lib/contextPanels.ts`: `MODULE_PANEL` is `null`
  for both, `OWN_SIDE_COLUMN` lists them).
  - The repository's contents (`RepoDetails`) are one panel of it, *Repository*, behind a
    `GitBranch` button on the view's rail (`components/layout/sidebar/RepoSidePanel.tsx`).
  - The editor's rail is now a shared component, `components/layout/ActivityRail.tsx`, because
    Changes has one too: *Changes* (the list to commit) and *Repository*.
  - The graph and Reviews keep the context column as it was: they have no column of their own to
    put it in.
- **One control folds it.** Pressing the rail button of the panel on screen folds the column, as in
  the editor before. ⌘B and the status bar's button fold the view's side column in every view that
  has one — the context column or the view's own — and the state is kept across runs
  (`layout_side_open`; `contextPanelOpen` used to reset on every start).
- **Which panel each view shows** is kept for the session, as the editor's was.
- **The editor's tree has a context menu** (right click, the Menu key or Shift+F10; the
  repository's own on the empty space): open, open with the default app, new file / new folder,
  reveal in Finder with the entry selected, open a terminal there, open in VS Code, copy the path
  or the relative path, rename in place, move to the trash. The three new operations are
  `11-files-search-terminal.md` FILE-020..022. The menu is the API sidebar's, moved to
  `components/common/ContextMenu.tsx` now that two areas use it.


### IV.15 File and folder icons from VS Code's Material Icon Theme (2026-12-15, against 4.0.2)

Asked for by the operator: the editor's folders were one grey lucide `Folder`, the same open or
closed, and each file a lucide glyph in a language colour (`lib/fileIcon.ts`). VS Code's Material
Icon Theme is what the operator reads trees with elsewhere.

What changed:

- **Every file and folder of the disk wears the theme's own icon**, through
  `components/common/FileTypeIcon.tsx`: the editor's tree (and its new-entry and rename rows), its
  tabs, breadcrumb, ⌘P, project search and anchors, the command bar's file rows, and the folders of
  the Changes tree. Folders have their open variant while expanded. The app's light mode uses the
  theme's `_light` variants. API collections, repositories (`project.color`) and the code map keep
  lucide: they are not files.
- **How a name is read** (`lib/materialIcons.ts`), as VS Code does: the exact file name first (also
  with its parent folder, for keys like `.config/stylelintrc`), then the longest extension the
  theme knows (`d.ts` before `ts`; `.env` is the extension `env`), then the plain file. Folders go
  by name, case ignored. `.dbml` has no icon in the theme and borrows `database`.
- **The git status colours the name, not the icon** — it used to tint both. The icon now says what
  the entry is, the name whether it changed, as in VS Code.
- **What it costs.** The package (`material-icon-theme`, MIT, `THIRD-PARTY-NOTICES.md`) ships
  1 261 SVGs, 5.1 MB, which `materialIcons()` in `vite.config.ts` serves in development and copies
  to `dist/material-icons/` in a build: files, so the WebView fetches the few on screen. Its
  manifest is 455 KB of JSON and loads as a chunk of its own when the renderer starts — in the
  entry chunk it measured 1.53 MB → 1.98 MB; with it apart the entry chunk is 1.53 MB. Until it
  arrives, every entry is drawn as the plain file or folder.
- `scripts/material-icons.test.mjs` checks that every name the lookup can return is a file the
  build serves, so a theme update that renames an icon fails the gate instead of drawing a broken
  image.

### IV.16 The table browser in Tools → DB connections (2026-12-15, against 4.0.2)

Asked for by the operator: row numbers as DataGrip and DBeaver show them, and a foreign key that
takes you to the row it names, "as DBeaver does". DB connections used to be a list and a form.
Specified in `docs/business-rules/26-db-browser.md`.

What changed:

- **The left column is a tree**, connection → schema → table, as in DataGrip's Database Explorer.
  - A schema level appears only where there are several.
  - Each connection has, on its row: a SQL console, ↻ to read the schema again, and a pencil that
    opens the form that used to be the whole screen.
  - A lock marks a read-only connection.
  - «Add» is unchanged.
- **The right side is tabs**: one per opened table and one per console, each named for what it
  shows. It falls back to a sentence saying how to open one, and the form takes the place of the
  tabs while it is open.
- **A table tab:**
  - Back/Forward, the table's name, the key filters as removable chips, a WHERE bar and Reload
    across the top.
  - A strip with «Add row», «Delete row», the pending count, Discard and Save. In place of the
    editing controls it shows why there is no editing: a read-only connection, or no key.
  - The grid, with the row number pinned left and the header pinned on top.
  - Paging and «Count rows» at the bottom.
- **Cells.**
  - Null is an italic, muted `NULL`.
  - A pending change is tinted amber, a new row green, a row to delete red and struck through.
  - A key's cell ends in a link icon, and its header carries the same mark.
- **The console** is a Monaco editor (language `sql`) above the same grid, read-only, with the
  rows, statements, rows affected and time beneath. A script that writes opens the same preview
  dialog a grid save does.
- **The connection form** gains «Read only» with a line saying what it refuses.

