import { useState } from "react";
import { AlertTriangle, Check, CheckCircle2, Copy, Info, X } from "lucide-react";
import { ToastContent, ToastDescription, ToastProvider, ToastRoot, ToastViewport, useToast, type ToastObject } from "@galarap/ui";
import { IconButton } from "./IconButton";
import { useCopy } from "../../lib/ui/useCopy";
import { TOAST_CLASS, TOAST_CONTENT_CLASS, TOAST_MESSAGE_CLASS, TOAST_VIEWPORT_CLASS } from "../../lib/ui/kitControls";
import { TOAST_DURATION_MS, toastManager, type ToastType } from "../../state/toastStore";

const ICONS = {
  error: AlertTriangle,
  success: CheckCircle2,
  info: Info,
};

const COLORS = {
  error: "var(--cf-danger)",
  success: "var(--cf-success)",
  info: "var(--cf-info)",
};

/**
 * Base UI hides a toast past its provider's `limit` (three by default). CodeFlow never did: every
 * toast stays until it expires or is closed.
 */
const NO_LIMIT = Number.MAX_SAFE_INTEGER;

/** No swipe to dismiss: a drag over a toast selects its message, as it always has. */
const NO_SWIPE: [] = [];

function ToastItem({ toast }: { toast: ToastObject<object> }) {
  const [copied, copy] = useCopy();
  // `pushToast` only ever raises the three types, with the message as a string description.
  const type = (toast.type ?? "error") as ToastType;
  const message = typeof toast.description === "string" ? toast.description : "";
  const Icon = ICONS[type];
  const color = COLORS[type];
  const isError = type === "error";

  return (
    <ToastRoot toast={toast} swipeDirection={NO_SWIPE} className={TOAST_CLASS} style={{ borderLeftColor: color, borderLeftWidth: 3 }}>
      {/* Inside `ToastContent`, which is what ties the message to the toast's accessible description. */}
      <ToastContent className={TOAST_CONTENT_CLASS}>
        <Icon size={15} className="mt-0.5 shrink-0" style={{ color }} aria-hidden />
        {/* `select-text` is load-bearing: `index.css` opts the whole `body` out of text selection, and
            this is where nearly every error in the app is shown — including the global
            `unhandledrejection` net. Without it the message could not be selected, and because
            Electron only offered Copy in its context menu when a selection was possible,
            right-clicking offered nothing either. Reporting an error meant retyping it. */}
        <ToastDescription className={TOAST_MESSAGE_CLASS} />
        {/* Only on errors. A "Connected to GitHub" is not something anyone copies, and a second
            button on every notice is noise where it is not a way out. */}
        {isError && (
          <IconButton
            label={copied ? "common.copied" : "common.copy"}
            icon={copied ? Check : Copy}
            className="-mt-1 shrink-0"
            onClick={() => copy(message)}
          />
        )}
        {/* CodeFlow's own button rather than the kit's `ToastClose`, which Base UI keeps out of the
            accessibility tree until the stack is hovered or focused: this one was always reachable. */}
        <IconButton label="common.close" icon={X} className="-mr-1 -mt-1 shrink-0" onClick={() => toastManager.close(toast.id)} />
      </ToastContent>
    </ToastRoot>
  );
}

/** Oldest at the top, newest at the bottom, as CodeFlow always stacked them; Base UI lists the newest first. */
function ToastStack() {
  const { toasts } = useToast();
  return [...toasts].reverse().map((toast) => <ToastItem key={toast.id} toast={toast} />);
}

/**
 * The toasts `pushToast` raises, on the kit's `Toast`. The viewport is Base UI's live region, always
 * mounted, so a toast is announced whether or not one was already up; it pauses every toast while the
 * pointer or focus is in it — reaching the copy button by keyboard takes longer than the five seconds
 * a toast lives — and F6 moves focus into it.
 *
 * It renders where `App` mounts it, not at the end of `<body>`: after the modals, so a toast is drawn
 * over an open one, and before `ConfirmModal`, which stays on top (`Modal` does the same, for the
 * same reason).
 */
export function ToastContainer() {
  const [host, setHost] = useState<HTMLSpanElement | null>(null);

  return (
    <span ref={setHost} className="contents">
      {host && (
        <ToastProvider toastManager={toastManager} viewport={false} timeout={TOAST_DURATION_MS} limit={NO_LIMIT}>
          <ToastViewport className={TOAST_VIEWPORT_CLASS} portalProps={{ container: host }}>
            <ToastStack />
          </ToastViewport>
        </ToastProvider>
      )}
    </span>
  );
}
