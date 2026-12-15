---
paths:
  - "frontend/**"
---
<!-- origin: 2026-12-02 — rewritten at /setup-project audit: the old text claimed the renderer was
     copied verbatim and frozen, which stopped being true once features grew it.
     review-by: 2027-03-02 — re-test with the rule removed; retire if not needed -->

# The renderer

Copied from CodeFlow 2.x and grown since (diagram editor, code map, Archify views). **Existing
screens are not being rewritten**: keep to the UX contract (`docs/UX-REDESIGN.md`) and the tests
beside the code, and change a 2.x file only for a reason the change itself states.

## The one door to the backend

`src/lib/bridge/host.ts` is the only file that knows Go exists. It owns the two service names
(`…/backend/bridge.Service`, `…/backend/desktop.HostService`) and exposes `invoke`, `listen` and
`host`. Nothing else imports `@wailsio/runtime`.

Generated bindings are deliberately unused: `Call.ByName` needs no build step and avoids a generated
TypeScript type competing with the hand-written `src/types/domain.ts`.

## WebKit is the target, not Chromium

Minimum macOS 26 (Safari 26+), so anchor positioning, the Popover API and `light-dark()` are native
and need no fallback. What WKWebView still does *not* do:

- `-webkit-app-region` — use `--wails-draggable: drag | no-drag`.
- `navigator.clipboard.writeText` without a live user gesture — use `copyText` from `lib/ui/useCopy`,
  which goes through Go. An image copy must hand `ClipboardItem` the `Promise<Blob>`, never an
  awaited one.
- `target="_blank"` — a capture-phase listener in `main.tsx` routes external links to
  `host.openExternal`. Do not add per-component handlers.
- `user-select` unprefixed — the built CSS must carry `-webkit-user-select`.

## Conventions

- No `any`: `unknown` plus narrowing. An `as` cast carries a comment saying why.
- Type-only imports use `import type`.
- No floating promises: `await`, return, or `void` with a reason.
- Named exports only.
- Registries are declared once and read everywhere: views in `lib/modules.ts` (each with its nav
  `group`), settings sections in `lib/settingsSections.ts`. Never a second hand-kept list. A new
  control in a settings panel adds its label key to its section's `keywords`, or Settings' search
  cannot find it.
- A `.tsx` file exports only components; constants, helpers and hooks it shares go in a sibling
  `.ts` (`modelOptions.ts`, `tabIds.ts`, `useResolveWithAi.ts`) — otherwise Vite cannot hot-swap it.
- A handler bound once (window listeners, Monaco, a native channel) reads current props through
  `useLatestRef` (`lib/ui/useLatestRef.ts`), never a ref assigned during render. A state reset on a
  prop change happens during render, keyed on that prop (`DbmlCanvas`'s `indexFor`), not in an effect.
- `@galarap/ui` (the owner's kit) is being adopted wave by wave; the plan is dev-harness's
  `adopt-ui-kit.md`. Its `--ui-*` tokens are bridged to `--cf-*` in `index.css`'s `:root`. A
  primitive on the kit keeps CoraFlow's look through `lib/ui/kitControls.ts`. tailwind-merge reads
  a CoraFlow type step (`text-ui`) as a colour, and Tailwind skips a class assembled at run time.
  A test drives `Select` through `components/common/selectTesting.ts`: its trigger is a
  `combobox`, and under jsdom it opens from the keyboard, not from a click. `ContextMenu` stands
  on the kit's `DropdownMenu`, not its `ContextMenu`, which is always modal; `Modal` renders its
  dialog in place, not at the end of `<body>` (`docs/UX-REDESIGN.md` II.3 says why for both).
  Toasts go through `toastStore`'s manager, which holds no list: a test renders `ToastContainer`
  and reads the screen, where an error's text appears twice (the toast and its hidden `alert`).
  A bordered text field is `TextField` / `TextArea` with a `look`; `scripts/ui-conventions.test.mjs`
  refuses a new hand-drawn `<input>` or `<textarea>` box outside `components/common/`.
- A file or folder of the disk is drawn with `FileTypeIcon` (`components/common/`, Material Icon
  Theme, `docs/UX-REDESIGN.md` IV.15) — never a lucide `File*`/`Folder`, which stay for what is
  not a file (projects, API collections, the code map).
- A hover wash is `hover:bg-overlay-hover`; `scripts/ui-conventions.test.mjs` refuses any
  `hover:bg-black/[…]` / `dark:hover:bg-white/[…]` pair.
- Tests live beside what they test, run with `vitest`. Logic tests are `.test.ts` in the `node`
  environment; a component test is `.test.tsx`, starts with `// @vitest-environment jsdom`, renders
  with `@testing-library/react`, and mocks only the module that reaches Go (see
  `components/layout/UpdateAlert.test.tsx`). No jest-dom: plain `expect` on what Testing Library finds.

## Known gap: lint is off

typescript-eslint refuses to load against TypeScript 7 until 7.1 ships a compiler API, so
`pnpm lint` runs **oxlint** (type-aware, on typescript-go) from `.oxlintrc.json`, which mirrors
`eslint.config.js`. A rule added to one belongs in the other until one is retired; `pnpm lint:eslint`
is the old command, kept for the day support lands.
