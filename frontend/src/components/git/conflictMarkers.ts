/**
 * Whether a proposed resolution still holds a conflict region.
 *
 * The AI leaves a region as a standard conflict when the two sides are genuinely incompatible, so
 * the user decides it instead of accepting a guess. Accepting a file with markers would commit them;
 * the dialog refuses until they are gone. Matched at the start of a line, as git writes them.
 */
export function hasConflictMarkers(text: string): boolean {
  return /^(<{7}|>{7})( |$)/m.test(text);
}
