/**
 * Whether text is an address a review can read a user story from (STORY-002): `http` or `https`
 * with a host. Checked before a run is started, so a typo is caught here rather than after a job
 * exists; the backend checks again, since the renderer is not the only caller it trusts.
 */
export function isStoryUrl(text: string): boolean {
  let parsed: URL;
  try {
    parsed = new URL(text.trim());
  } catch {
    return false;
  }
  return (parsed.protocol === "http:" || parsed.protocol === "https:") && parsed.hostname !== "";
}

/** What a review command is sent: the trimmed address, or nothing when none was given. */
export function storyUrlParam(text: string): string | null {
  const trimmed = text.trim();
  return trimmed ? trimmed : null;
}
