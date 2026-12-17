/**
 * The backend's marker for "this folder exists, but the operating system will not let CoraFlow open
 * it" (XLANG-021) — on macOS, the privacy permission for ~/Documents, ~/Desktop or ~/Downloads that
 * is missing or was dropped.
 *
 * `VERBATIM`. Composed in `backend/shared/folderaccess` and matched here by text, like
 * `DB_CONNECTION_REFUSED: `. Changing one side alone breaks it silently: the git views vanish again
 * and the raw marker reaches a toast.
 */
export const FOLDER_ACCESS_DENIED = "FOLDER_ACCESS_DENIED: ";

/**
 * The folder the system refused, or `null` when the failure is something else.
 *
 * Found by index rather than `startsWith`: an invoke rejection reaches here as an `Error`, whose
 * `String()` puts "Error: " in front of the backend's message.
 */
export function deniedFolder(error: unknown): string | null {
  const text = String(error);
  const at = text.indexOf(FOLDER_ACCESS_DENIED);
  if (at < 0) return null;
  const path = text.slice(at + FOLDER_ACCESS_DENIED.length).trim();
  return path === "" ? null : path;
}
