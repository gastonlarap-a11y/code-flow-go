// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { translate } from "../../state/languageStore";
import type { TranslationKey } from "../../lib/i18n/translations";

// The one module that reaches Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
}));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { useAgentsStore } = await import("../../state/agentsStore");
const { PresetsDialog } = await import("./PresetsDialog");

const t = translate;
const aider = { id: "aider", label: "Aider", command: "aider", worktree: true, builtin: false };

const field = (key: TranslationKey) => screen.getByLabelText(t(key)) as HTMLInputElement;
const savedPresets = () => JSON.parse(String(api.setSetting.mock.lastCall?.[1])) as { id: string; label: string; command: string }[];

beforeEach(() => {
  vi.clearAllMocks();
  useAgentsStore.setState({ userPresets: [aider] });
});

afterEach(() => {
  cleanup();
});

describe("PresetsDialog", () => {
  it("edits an own preset in place, keeping its id", async () => {
    render(<PresetsDialog onClose={() => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: t("agents.editPreset") }));
    expect(field("agents.presetCommand").value).toBe("aider");

    fireEvent.change(field("agents.presetCommand"), { target: { value: "aider --yes" } });
    fireEvent.click(screen.getByRole("button", { name: t("agents.updatePreset") }));
    fireEvent.click(screen.getByRole("button", { name: t("common.save") }));

    await vi.waitFor(() => expect(api.setSetting).toHaveBeenCalled());
    expect(savedPresets()).toEqual([expect.objectContaining({ id: "aider", label: "Aider", command: "aider --yes" })]);
  });

  it("copies a built-in preset into the form and refuses a name already taken", () => {
    render(<PresetsDialog onClose={() => undefined} />);
    fireEvent.click(screen.getAllByRole("button", { name: t("agents.duplicatePreset") })[0]!);
    expect(field("agents.presetCommand").value).toBe("claude");
    expect(field("agents.presetLabel").value).toBe(t("agents.presetCopyOf", { label: "Claude Code" }));

    fireEvent.change(field("agents.presetLabel"), { target: { value: "aider" } });
    expect(screen.getByRole("alert").textContent).toBe(t("agents.presetDuplicateLabel"));
    const add = screen.getByRole("button", { name: t("agents.addPreset") }) as HTMLButtonElement;
    expect(add.disabled).toBe(true);
  });
});
