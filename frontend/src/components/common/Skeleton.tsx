import { Skeleton as KitSkeleton } from "@galarap/ui";
import type { CSSProperties } from "react";

/**
 * `@galarap/ui`'s skeleton, which adds `aria-hidden` to a block that says nothing to a screen
 * reader, drawn as CodeFlow's: `.cf-skeleton` (`index.css`) is the shimmer, its 6px radius and its
 * Reduce Motion stop. It sits outside any `@layer`, so it wins over the kit's `animate-pulse`,
 * `bg-muted` and radius — and over a caller's `rounded-*`, as it always has.
 */
export function Skeleton({ className = "", style }: { className?: string; style?: CSSProperties }) {
  return <KitSkeleton className={className ? `cf-skeleton ${className}` : "cf-skeleton"} style={style} />;
}

export function SkeletonRows({ count = 6, className = "" }: { count?: number; className?: string }) {
  return (
    <div className={`space-y-2 p-2 ${className}`}>
      {Array.from({ length: count }).map((_, i) => (
        <Skeleton key={i} className="h-4" style={{ width: `${55 + ((i * 13) % 40)}%` }} />
      ))}
    </div>
  );
}
