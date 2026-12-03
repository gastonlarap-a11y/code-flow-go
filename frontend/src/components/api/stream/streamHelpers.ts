import type { useT } from "../../../state/languageStore";

// What the streaming panels share besides components. Kept outside `shared.tsx` so that file
// exports only components, which is what lets Vite hot-swap it in place.

type Translate = ReturnType<typeof useT>;

export type ConnectionStatus = "connecting" | "open" | "closed" | "error";

export const INPUT =
  "w-full rounded-md border border-[var(--cf-border)] bg-transparent px-2 py-1 text-ui outline-none focus:border-[var(--cf-accent)] disabled:opacity-50";

export function statusLabel(status: ConnectionStatus, t: Translate): string {
  switch (status) {
    case "connecting":
      return t("api.connecting");
    case "open":
      return t("api.connected");
    case "error":
      return t("api.ws.error");
    case "closed":
      return t("api.disconnected");
  }
}

/** Blank counts as valid: an empty payload is sent as-is rather than refused. */
export function isJson(text: string): boolean {
  if (text.trim() === "") return true;
  try {
    JSON.parse(text);
    return true;
  } catch {
    return false;
  }
}

/** A non-negative integer from a text field, or `fallback` when it isn't one. */
export function toInt(value: string, fallback: number): number {
  const parsed = Number.parseInt(value, 10);
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : fallback;
}
