import { useId, useState, type ReactNode } from "react";
import { X, type LucideIcon } from "lucide-react";
import { Dialog as KitDialog, DialogContent as KitDialogContent } from "@galarap/ui";
import { IconButton } from "./IconButton";
import { useT } from "../../state/languageStore";
import type { TranslationKey } from "../../lib/i18n/translations";
import {
  MODAL_BACKDROP_CLASS,
  MODAL_PORTAL_CLASS,
  MODAL_VIEWPORT_CLASS,
  modalPanelClass,
  type ModalSize,
} from "../../lib/ui/kitControls";

export type { ModalSize } from "../../lib/ui/kitControls";

/**
 * One modal shell, replacing 22 hand-rolled ones, on the kit's `Dialog` (wave W3 of the adoption).
 *
 * It began on `lib/useDialog.ts` and `lib/useFocusTrap.ts`, which the dialogs that are not this
 * shell still use: `role`, `aria-modal`, an accessible name, a Tab trap, focus restored to whatever
 * opened it. The kit's `Dialog` (Base UI) now does the trap and the restore; what this shell keeps
 * is the *chrome* — the scrim, the Escape rule, the click outside, the heading, and a labelled close
 * `X` — and CodeFlow's look, from `lib/ui/kitControls.ts`. What differs from before: the Tab trap
 * wraps one frame later (Base UI's focus guards), and the arrow, Home and End keys no longer leave
 * the panel for window listeners.
 *
 * ## Why not `<dialog>`
 *
 * The obvious implementation is the native element, and it is the wrong one here. `showModal()`
 * promotes the dialog into the top layer, and five of this app's modals contain a `Select` whose
 * listbox is a `createPortal` into `document.body` at `z-[9999]` — below the top layer, therefore
 * invisible and unreachable the moment the dialog is native (`CreatePrModal`, `ConnectGithubModal`,
 * `ConnectAdoModal`, `ExportModal`, `EnvironmentModal`). The same holds for `ColorSwatchPicker`,
 * `ChatModelPicker` and `CodeSnippetPanel`. Revisit this when those four move to the popover API;
 * until then, positioned elements — Base UI's dialog is not native either — are correct.
 */
export function Modal({
  title,
  titleText,
  titleParams,
  subtitle,
  icon: Icon,
  size = "md",
  onClose,
  dismissible = true,
  scroll = false,
  fill = false,
  toolbar,
  footer,
  fileDropTarget = false,
  children,
}: {
  title?: TranslationKey;
  /**
   * An already-formed title, for the few whose heading is data rather than a phrase — a stash
   * message, a file name. Exactly one of `title` / `titleText` is expected.
   */
  titleText?: string;
  titleParams?: Record<string, string | number>;
  /** Secondary line under the heading: what this dialog is about, when the title cannot say it. */
  subtitle?: string;
  /** Optional glyph beside the heading, matching the pattern the existing modals already use. */
  icon?: LucideIcon;
  size?: ModalSize;
  /** Called by the close button, by Escape and by a click on the scrim. */
  onClose: () => void;
  /**
   * Set to `false` while an operation is in flight, which hides the close affordance and inerts
   * Escape and the scrim. `CloneRepoModal` does this by hand today so a half-finished clone cannot
   * be dismissed out from under itself.
   */
  dismissible?: boolean;
  /**
   * Caps the panel at 80vh and scrolls the body inside it, instead of letting a long dialog grow
   * past the window. For lists and editors; a short form does not want it.
   */
  scroll?: boolean;
  /**
   * With `scroll`, hold the panel at its full height instead of shrinking to fit. For the ones whose
   * body is an editable table — otherwise the whole dialog jumps every time a row is added.
   */
  fill?: boolean;
  /** Controls in the header, before the close button. */
  toolbar?: ReactNode;
  /** Right-aligned action row. Put a `Button` per action here, primary last. */
  footer?: ReactNode;
  /**
   * Accept dropped files anywhere over this dialog.
   *
   * The webview reports a file drop only for an element carrying `data-file-drop-target`, and it
   * goes on the full-screen scrim rather than an inner zone because the one dialog that wants it
   * (`ImportModal`) has always accepted a drop anywhere while it is open, with no hit-testing.
   */
  fileDropTarget?: boolean;
  children: ReactNode;
}) {
  const t = useT();
  const titleId = useId();
  // Captured during render, before React applies an `autoFocus` inside the panel — the reason is
  // in `useFocusTrap`: read any later, it is the dialog's own field.
  const [opener] = useState(() =>
    document.activeElement instanceof HTMLElement ? document.activeElement : null,
  );
  // Where the dialog's DOM goes: here, in the tree, and not at the end of `<body>`. The modal has
  // always stacked among its neighbours as the inline overlay it was — a toast raised while it is
  // open is drawn above its scrim because `ToastContainer` comes later in the document.
  // State, not a ref: Base UI reads the container when the portal mounts, which is before a ref is
  // set, and falls back to `<body>`. So the dialog mounts one render after its host.
  const [host, setHost] = useState<HTMLSpanElement | null>(null);

  return (
    <span ref={setHost} className="contents">
      {host && (
        <KitDialog
          open
          // Focus stays inside, as before; the page is neither scroll-locked nor made inert, because
          // CodeFlow's modal never did either and a toast's Copy button stays clickable over it.
          modal="trap-focus"
          disablePointerDismissal={!dismissible}
          onOpenChange={(open, details) => {
            if (open || !dismissible) return;
            // An Escape something inside already took — an open menu closing itself — is not the dialog's.
            if (details.reason === "escape-key" && details.event.defaultPrevented) return;
            onClose();
          }}
        >
          <KitDialogContent
            aria-modal
            aria-labelledby={titleId}
            // An `autoFocus` field inside keeps the focus it took; otherwise the first control has it.
            initialFocus={() => {
              const active = document.activeElement;
              return active instanceof HTMLElement && active.closest("[data-slot=dialog-content]") ? active : true;
            }}
            finalFocus={() => opener ?? true}
            // The panel's clicks stay in the panel: in React they would otherwise reach whatever
            // rendered the modal — a tree row, a card — through the portal.
            onClick={(event) => event.stopPropagation()}
            portalProps={{ container: host, className: MODAL_PORTAL_CLASS }}
            backdropProps={{ className: MODAL_BACKDROP_CLASS }}
            viewportProps={{
              className: MODAL_VIEWPORT_CLASS,
              // The webview reports a file drop only over an element carrying this attribute.
              ...(fileDropTarget ? { "data-file-drop-target": "" } : {}),
            }}
            className={modalPanelClass(size, scroll, fill)}
          >
            <div className="flex shrink-0 items-center gap-2 border-b border-[var(--cf-border)] px-4 py-3">
              {Icon && <Icon size={16} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />}
              <div className="min-w-0 flex-1">
                {/* A real heading, not a styled div: it is what `aria-labelledby` points at. */}
                <h2 id={titleId} className="truncate text-body font-semibold text-[var(--cf-text)]">
                  {titleText ?? (title ? t(title, titleParams) : "")}
                </h2>
                {subtitle && (
                  <p className="truncate text-badge text-[var(--cf-text-muted)]">{subtitle}</p>
              )}
            </div>
            <div className="flex shrink-0 items-center gap-1">
              {toolbar}
              {dismissible && <IconButton label="common.close" icon={X} onClick={onClose} />}
            </div>
          </div>

          <div className={`px-4 py-4${scroll ? " min-h-0 flex-1 overflow-auto" : ""}`}>{children}</div>

          {footer && (
            <div className="flex shrink-0 justify-end gap-2 border-t border-[var(--cf-border)] px-4 py-3">
              {footer}
            </div>
          )}
        </KitDialogContent>
      </KitDialog>
      )}
    </span>
  );
}
