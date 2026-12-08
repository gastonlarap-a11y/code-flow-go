// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Database } from "lucide-react";
import { EmptyState } from "./EmptyState";

afterEach(() => {
  cleanup();
});

describe("EmptyState", () => {
  it("offers its action under the text", () => {
    const create = vi.fn();
    render(<EmptyState icon={Database} title="No schemas yet" action={<button onClick={create}>New schema</button>} />);

    fireEvent.click(screen.getByRole("button", { name: "New schema" }));

    expect(create).toHaveBeenCalledOnce();
  });

  it("is only text without one", () => {
    render(<EmptyState icon={Database} title="No schemas yet" />);

    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.getByText("No schemas yet")).toBeTruthy();
  });
});
