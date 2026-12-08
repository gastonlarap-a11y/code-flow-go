import { useRef } from "react";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { useT } from "../../state/languageStore";
import { keyedSize } from "../../lib/ui/resizeKeys";

interface ResizeHandleProps {
  axis: "x" | "y";
  value: number;
  min: number;
  max: number;
  onChange: (value: number) => void;
  onCommit: (value: number) => void;
  /** Set when the handle sits to the left/top of the panel it resizes, so dragging
   * toward the panel should still grow it (e.g. a panel anchored to the right edge). */
  invert?: boolean;
}

export function ResizeHandle({ axis, value, min, max, onChange, onCommit, invert }: ResizeHandleProps) {
  const t = useT();
  const valueRef = useLatestRef(value);
  const dragStart = useRef<{ pos: number; value: number } | null>(null);

  const posOf = (e: React.PointerEvent) => (axis === "x" ? e.clientX : e.clientY);

  const handlePointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    dragStart.current = { pos: posOf(e), value: valueRef.current };
  };

  const handlePointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (!dragStart.current) return;
    let delta = posOf(e) - dragStart.current.pos;
    if (invert) delta = -delta;
    onChange(Math.min(max, Math.max(min, dragStart.current.value + delta)));
  };

  const handlePointerUp = () => {
    if (!dragStart.current) return;
    dragStart.current = null;
    onCommit(valueRef.current);
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    const next = keyedSize(e.key, e.shiftKey, { axis, value: valueRef.current, min, max, invert });
    if (next === null) return;
    e.preventDefault();
    onChange(next);
    onCommit(next);
  };

  return (
    // A window splitter in ARIA's terms: focusable, its size announced, moved with the arrow keys.
    // The orientation is the line's, so the handle between two columns is a vertical separator.
    <div
      role="separator"
      tabIndex={0}
      aria-label={t("common.resizeHandle")}
      aria-orientation={axis === "x" ? "vertical" : "horizontal"}
      aria-valuenow={Math.round(value)}
      aria-valuemin={min}
      aria-valuemax={max}
      onPointerDown={handlePointerDown}
      onPointerMove={handlePointerMove}
      onPointerUp={handlePointerUp}
      onKeyDown={handleKeyDown}
      className={`group flex shrink-0 select-none items-center justify-center outline-none ${
        axis === "x" ? "w-1.5 cursor-col-resize" : "h-1.5 cursor-row-resize"
      }`}
    >
      {/* A hairline at rest; under the pointer or the keyboard it thickens into a pill. */}
      <div
        className={`rounded-full bg-transparent transition-all duration-150 group-hover:bg-[var(--cf-accent)]/50 group-focus-visible:bg-[var(--cf-accent)] group-active:bg-[var(--cf-accent)] motion-reduce:transition-none ${
          axis === "x"
            ? "h-full w-px group-hover:h-10 group-hover:w-1 group-focus-visible:h-10 group-focus-visible:w-1"
            : "h-px w-full group-hover:h-1 group-hover:w-10 group-focus-visible:h-1 group-focus-visible:w-10"
        }`}
      />
    </div>
  );
}
