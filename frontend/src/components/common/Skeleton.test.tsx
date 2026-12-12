// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render } from "@testing-library/react";
import { Skeleton, SkeletonRows } from "./Skeleton";

afterEach(cleanup);

describe("Skeleton", () => {
  it("is the kit's block, hidden from screen readers, carrying CodeFlow's shimmer", () => {
    const { container } = render(<Skeleton className="h-8 w-full" style={{ width: "35%" }} />);
    const block = container.firstElementChild;
    expect(block?.getAttribute("data-slot")).toBe("skeleton");
    expect(block?.getAttribute("aria-hidden")).toBe("true");
    expect(block?.className.split(/\s+/)).toEqual(expect.arrayContaining(["cf-skeleton", "h-8", "w-full"]));
    expect((block as HTMLElement | null)?.style.width).toBe("35%");
  });

  it("draws one row per count, each a skeleton", () => {
    const { container } = render(<SkeletonRows count={3} />);
    expect(container.querySelectorAll(".cf-skeleton")).toHaveLength(3);
  });
});
