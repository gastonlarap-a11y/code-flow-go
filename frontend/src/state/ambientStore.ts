import { create } from "zustand";
import { getSetting, setSetting } from "../lib/ipc/commands";

const KEY = "ui_ambient_bg";

interface AmbientState {
  /** Whether the soft colour wash behind the panels is painted. On unless the person turned it off. */
  on: boolean;
  init: () => Promise<void>;
  setOn: (on: boolean) => Promise<void>;
}

/**
 * The ambient background (UX-REDESIGN II.4) as a choice rather than a fixture.
 *
 * It stays on by default — the panels are designed to float over it — but nothing could turn it
 * off, and to some eyes the three colour blobs are noise behind code. Its own store, like
 * `densityStore`, because it writes to the document: `data-ambient="off"` on the root is all the
 * CSS needs, so no view re-renders.
 */
export const useAmbientStore = create<AmbientState>((set) => ({
  on: true,

  init: async () => {
    const raw = await getSetting(KEY).catch(() => null);
    apply(raw !== "off", set);
  },

  setOn: async (on) => {
    apply(on, set);
    await setSetting(KEY, on ? "on" : "off");
  },
}));

function apply(on: boolean, set: (partial: Partial<AmbientState>) => void): void {
  if (on) delete document.documentElement.dataset.ambient;
  else document.documentElement.dataset.ambient = "off";
  set({ on });
}
