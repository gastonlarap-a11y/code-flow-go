// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { translate as t } from "../../state/languageStore";
import { FetchOnOpenSelect } from "./FetchOnOpenSelect";

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  // jsdom lays nothing out; the Select scrolls its chosen option into view on opening.
  Element.prototype.scrollIntoView = () => {};
});

afterEach(() => {
  cleanup();
});

/** The Select's own button: the one that opens a listbox. */
const trigger = () => {
  const found = screen.getAllByRole("button").find((button) => button.getAttribute("aria-haspopup") === "listbox");
  if (!found) throw new Error("no select on screen");
  return found;
};

const pick = (label: string) => {
  fireEvent.click(trigger());
  fireEvent.click(screen.getByRole("option", { name: label }));
};

// GIT-056: a project's own answer to "fetch when I am opened?".
describe("FetchOnOpenSelect", () => {
  it("shows the project's answer, and the setting's when it has none", () => {
    render(<FetchOnOpenSelect value="never" label="settings.projectFetchOnOpen" onChange={() => {}} />);
    expect(trigger().textContent).toContain(t("fetchOnOpen.never"));

    cleanup();
    render(<FetchOnOpenSelect value={null} label="settings.projectFetchOnOpen" onChange={() => {}} />);
    expect(trigger().textContent).toContain(t("fetchOnOpen.default"));
  });

  it("answers with the mode picked, and with null for the setting", () => {
    const onChange = vi.fn();
    render(<FetchOnOpenSelect value={null} label="settings.projectFetchOnOpen" onChange={onChange} />);

    pick(t("fetchOnOpen.never"));
    expect(onChange).toHaveBeenLastCalledWith("never");

    pick(t("fetchOnOpen.default"));
    expect(onChange).toHaveBeenLastCalledWith(null);
  });

  it("for a whole workspace shows no choice of its own, only what it is", () => {
    const onChange = vi.fn();
    render(<FetchOnOpenSelect value={undefined} label="settings.workspaceFetchOnOpen" onChange={onChange} />);
    expect(trigger().textContent).toContain(t("settings.workspaceFetchOnOpen"));

    pick(t("fetchOnOpen.always"));
    expect(onChange).toHaveBeenLastCalledWith("always");
  });
});
