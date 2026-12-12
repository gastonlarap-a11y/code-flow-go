import { create } from "zustand";
import { createToastManager } from "@galarap/ui";

export type ToastType = "error" | "success" | "info";

/**
 * The queue the kit's toasts read: `ToastContainer` hands it to `ToastProvider`. It is made here,
 * outside React, because toasts are raised from stores and request helpers as much as from
 * components. This is the only list of toasts — the store below keeps none of its own.
 */
export const toastManager = createToastManager();

/** How long a toast stays up while nothing holds it, in milliseconds. */
export const TOAST_DURATION_MS = 5000;

interface ToastState {
  pushToast: (message: string, type?: ToastType) => void;
  dismissToast: (id: string) => void;
}

/**
 * The API every caller uses, kept as it was before the toasts moved onto the kit: a zustand store
 * whose actions forward to `toastManager`. Tests mock this module, not the kit.
 */
export const useToastStore = create<ToastState>(() => ({
  pushToast: (message, type = "error") => {
    toastManager.add({
      description: message,
      type,
      // An error interrupts; a success or an info note does not. Base UI announces a high-priority
      // toast through an `alert` the moment it appears and the rest through its polite live region —
      // the same split `UpdateAlert` makes.
      priority: type === "error" ? "high" : "low",
      timeout: TOAST_DURATION_MS,
    });
  },

  dismissToast: (id) => toastManager.close(id),
}));

export const pushErrorToast = (message: string) => useToastStore.getState().pushToast(message, "error");
