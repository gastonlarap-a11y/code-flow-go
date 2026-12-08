// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import { StoryUrlField } from "./StoryUrlField";

afterEach(cleanup);

const input = () => screen.getByLabelText<HTMLInputElement>(translate("story.label"));

describe("StoryUrlField", () => {
  it("is optional: empty, it explains itself and flags nothing", () => {
    render(<StoryUrlField value="" onChange={vi.fn()} disabled={false} />);

    expect(input().value).toBe("");
    expect(input().getAttribute("aria-invalid")).toBe("false");
    expect(screen.getByText(translate("story.hint"))).toBeTruthy();
  });

  it("hands every edit to its owner", () => {
    const onChange = vi.fn();
    render(<StoryUrlField value="" onChange={onChange} disabled={false} />);

    fireEvent.change(input(), { target: { value: "https://example.com/hu/42" } });

    expect(onChange).toHaveBeenCalledExactlyOnceWith("https://example.com/hu/42");
  });

  it("says when what was typed is not an address a review can read", () => {
    render(<StoryUrlField value="AB#1234" onChange={vi.fn()} disabled={false} />);

    expect(input().getAttribute("aria-invalid")).toBe("true");
    expect(screen.getByText(translate("story.invalid"))).toBeTruthy();
  });

  it("cannot be edited while a review runs", () => {
    render(<StoryUrlField value="https://example.com/hu/42" onChange={vi.fn()} disabled />);

    expect(input().disabled).toBe(true);
  });
});
