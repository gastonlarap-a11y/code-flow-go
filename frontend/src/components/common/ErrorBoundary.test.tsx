// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { ErrorBoundary } from "./ErrorBoundary";

function Screen({ broken, name }: { broken: boolean; name: string }) {
  if (broken) throw new Error(`${name} failed`);
  return <p>{name} works</p>;
}

describe("ErrorBoundary", () => {
  beforeEach(() => {
    // React and the boundary both log the caught error; the test is about what renders.
    vi.spyOn(console, "error").mockImplementation(() => {});
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  test("shows the fallback instead of the screen that threw", () => {
    render(
      <ErrorBoundary area="Graph" resetKey="graph">
        <Screen broken name="graph" />
      </ErrorBoundary>,
    );

    expect(screen.queryByText("graph works")).toBeNull();
    expect(screen.getAllByRole("button").length).toBeGreaterThan(0);
  });

  test("a new resetKey clears the error and renders the new screen", () => {
    const { rerender } = render(
      <ErrorBoundary area="Graph" resetKey="graph">
        <Screen broken name="graph" />
      </ErrorBoundary>,
    );

    rerender(
      <ErrorBoundary area="Editor" resetKey="editor">
        <Screen broken={false} name="editor" />
      </ErrorBoundary>,
    );

    expect(screen.getByText("editor works")).toBeTruthy();
  });

  test("the same resetKey keeps the fallback", () => {
    const { rerender } = render(
      <ErrorBoundary area="Graph" resetKey="graph">
        <Screen broken name="graph" />
      </ErrorBoundary>,
    );

    rerender(
      <ErrorBoundary area="Graph" resetKey="graph">
        <Screen broken={false} name="graph" />
      </ErrorBoundary>,
    );

    expect(screen.queryByText("graph works")).toBeNull();
  });
});
