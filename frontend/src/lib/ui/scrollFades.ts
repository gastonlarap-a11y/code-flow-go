import { useEffect, useState } from "react";

/**
 * Which edges of a horizontal strip have tabs beyond them. One pixel of slack on each side: a strip
 * scrolled to its end can report a fractional `scrollLeft` a hair short of the maximum.
 */
export function fadeEdges(scrollLeft: number, scrollWidth: number, clientWidth: number): { start: boolean; end: boolean } {
  const max = scrollWidth - clientWidth;
  return { start: scrollLeft > 1, end: scrollLeft < max - 1 };
}

/**
 * Fades the edges of a horizontally scrolling strip where more of it is hidden, so a row of tabs
 * that runs past its card reads as "there is more" instead of being cut off against the border.
 * The element gets `data-fade-start` / `data-fade-end`, and `.cf-scroll-fades` in `index.css` turns
 * them into a mask. Answers a callback ref: the strips mount and unmount with what they list.
 */
export function useScrollFades(): (element: HTMLElement | null) => void {
  const [element, setElement] = useState<HTMLElement | null>(null);

  useEffect(() => {
    if (!element) return;
    const update = () => {
      const { start, end } = fadeEdges(element.scrollLeft, element.scrollWidth, element.clientWidth);
      element.toggleAttribute("data-fade-start", start);
      element.toggleAttribute("data-fade-end", end);
    };
    update();
    element.addEventListener("scroll", update, { passive: true });
    // The strip's own width changes with the window; its content, with every tab opened or closed.
    // WebKit and WebView2 have ResizeObserver; jsdom does not, and there the content alone is watched.
    const resized = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(update);
    resized?.observe(element);
    const changed = new MutationObserver(update);
    changed.observe(element, { childList: true, subtree: true });
    return () => {
      element.removeEventListener("scroll", update);
      resized?.disconnect();
      changed.disconnect();
    };
  }, [element]);

  return setElement;
}
