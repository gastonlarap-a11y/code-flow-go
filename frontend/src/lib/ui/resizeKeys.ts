/** One arrow press moves the edge this far; with Shift, four times as far. */
const KEY_STEP = 16;

/**
 * The size an arrow key, Home or End asks for, or null for any other key. An `x` handle answers to
 * left and right, a `y` handle to up and down; `invert` flips which of them grows the panel, as it
 * does for a drag.
 */
export function keyedSize(
  key: string,
  shift: boolean,
  { axis, value, min, max, invert }: { axis: "x" | "y"; value: number; min: number; max: number; invert?: boolean | undefined },
): number | null {
  if (key === "Home") return min;
  if (key === "End") return max;
  const [less, more] = axis === "x" ? ["ArrowLeft", "ArrowRight"] : ["ArrowUp", "ArrowDown"];
  if (key !== less && key !== more) return null;
  const step = (shift ? KEY_STEP * 4 : KEY_STEP) * (key === more ? 1 : -1) * (invert ? -1 : 1);
  return Math.min(max, Math.max(min, value + step));
}
