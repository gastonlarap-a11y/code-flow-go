// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";

// The page, not the panels: each panel is its own tested component, and reaching Go is theirs.
vi.mock("./ThemeSettings", () => ({ ThemeSettings: () => <p>appearance panel</p> }));
vi.mock("./GeneralSettings", () => ({ GeneralSettings: () => <p>general panel</p> }));
vi.mock("./ShortcutsSettings", () => ({ ShortcutsSettings: () => <p>shortcuts panel</p> }));
vi.mock("./ProjectsSettings", () => ({ ProjectsSettings: () => <p>projects panel</p> }));
vi.mock("./GitSettings", () => ({ GitSettings: () => <p>git panel</p> }));
vi.mock("./IntegrationsSettings", () => ({ IntegrationsSettings: () => <p>integrations panel</p> }));
vi.mock("./ClaudeSettings", () => ({ ClaudeSettings: () => <p>ai panel</p> }));
vi.mock("./RequirementsSettings", () => ({ RequirementsSettings: () => <p>requirements panel</p> }));
vi.mock("./UpdateSection", () => ({ UpdateSection: () => <p>updates panel</p> }));
vi.mock("./ReviewSettings", () => ({ ReviewSettings: () => <p>review panel</p> }));
vi.mock("./SddSettings", () => ({ SddSettings: () => <p>sdd panel</p> }));
vi.mock("./SkillsSettings", () => ({ SkillsSettings: () => <p>skills panel</p> }));
vi.mock("./McpSettings", () => ({ McpSettings: () => <p>mcps panel</p> }));
vi.mock("../api/ApiSettings", () => ({ ApiSettingsBody: () => <p>api panel</p> }));

const { useUiStore } = await import("../../state/uiStore");
const { SettingsView } = await import("./SettingsView");

const t = translate;
const nav = () => screen.getByRole("navigation", { name: t("statusbar.settings") });
const search = () => screen.getByRole("searchbox", { name: t("settings.searchPlaceholder") });

beforeEach(() => {
  useUiStore.setState({ settingsOpen: true, settingsSection: "updates" });
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("SettingsView", () => {
  it("is a page with the open section's panel, and Back leaves it", async () => {
    render(<SettingsView />);

    expect(screen.getByRole("heading", { level: 2, name: t("statusbar.settings") })).toBeTruthy();
    expect(screen.getByText("updates panel")).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: t("settings.back") }));

    expect(useUiStore.getState().settingsOpen).toBe(false);
  });

  it("starts with the cursor in the search box", () => {
    render(<SettingsView />);

    expect(document.activeElement).toBe(search());
  });

  it("narrows the sections to what matches, naming the setting that did", async () => {
    render(<SettingsView />);

    await userEvent.type(search(), "proxy");

    const rows = within(nav()).getAllByRole("button");
    expect(rows).toHaveLength(1);
    expect(rows[0]?.textContent).toContain(t("api.settings.title"));
    expect(rows[0]?.textContent).toContain(t("api.settings.proxy"));

    await userEvent.click(rows[0] as HTMLElement);
    expect(screen.getByText("api panel")).toBeTruthy();
  });

  it("says so when nothing matches", async () => {
    render(<SettingsView />);

    await userEvent.type(search(), "zzqx");

    expect(within(nav()).queryAllByRole("button")).toHaveLength(0);
    expect(within(nav()).getByText(t("settings.searchEmpty", { query: "zzqx" }))).toBeTruthy();
  });

  it("spends the first Escape clearing the search, the second leaving the page", async () => {
    render(<SettingsView />);

    await userEvent.type(search(), "proxy");
    await userEvent.keyboard("{Escape}");

    expect((search() as HTMLInputElement).value).toBe("");
    expect(useUiStore.getState().settingsOpen).toBe(true);

    await userEvent.keyboard("{Escape}");

    expect(useUiStore.getState().settingsOpen).toBe(false);
  });
});
