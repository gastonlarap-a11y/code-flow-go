// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { translate as t } from "../../state/languageStore";
import { FetchOnOpenSelect } from "./FetchOnOpenSelect";
import { chooseOption } from "../common/selectTesting";

beforeEach(() => {
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  // jsdom lays nothing out; the Select scrolls its chosen option into view on opening.
  Element.prototype.scrollIntoView = () => {};
});

afterEach(() => {
  cleanup();
});

/** The Select's trigger: the combobox that opens a listbox. */
const trigger = () => {
  const found = screen.getAllByRole("combobox").find((box) => box.getAttribute("aria-haspopup") === "listbox");
  if (!found) throw new Error("no select on screen");
  return found;
};

const pick = (label: string) => chooseOption(trigger(), label);

// GIT-056: a project's own answer to "fetch when I am opened?".
describe("FetchOnOpenSelect", () => {
  it("shows the project's answer, and the setting's when it has none", () => {
    render(<FetchOnOpenSelect value="never" label="settings.projectFetchOnOpen" onChange={() => {}} />);
    expect(trigger().textContent).toContain(t("fetchOnOpen.never"));

    cleanup();
    render(<FetchOnOpenSelect value={null} label="settings.projectFetchOnOpen" onChange={() => {}} />);
    expect(trigger().textContent).toContain(t("fetchOnOpen.default"));
  });

  it("answers with the mode picked, and with null for the setting", async () => {
    const onChange = vi.fn();
    render(<FetchOnOpenSelect value={null} label="settings.projectFetchOnOpen" onChange={onChange} />);

    await pick(t("fetchOnOpen.never"));
    expect(onChange).toHaveBeenLastCalledWith("never");

    await pick(t("fetchOnOpen.default"));
    expect(onChange).toHaveBeenLastCalledWith(null);
  });

  it("for a whole workspace shows no choice of its own, only what it is", async () => {
    const onChange = vi.fn();
    render(<FetchOnOpenSelect value={undefined} label="settings.workspaceFetchOnOpen" onChange={onChange} />);
    expect(trigger().textContent).toContain(t("settings.workspaceFetchOnOpen"));

    await pick(t("fetchOnOpen.always"));
    expect(onChange).toHaveBeenLastCalledWith("always");
  });
});
