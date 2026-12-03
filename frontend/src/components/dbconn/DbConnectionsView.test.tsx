// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import type { DbmlConnection } from "../../types/domain";

// The one module that reaches Go; nothing here should.
vi.mock("../../lib/ipc/commands", () => ({
  dbmlListConnections: vi.fn(),
  dbmlSaveConnection: vi.fn(),
  dbmlTestConnection: vi.fn(() => Promise.resolve()),
  dbmlDeleteConnection: vi.fn(() => Promise.resolve()),
}));
vi.mock("../../lib/ipc/apiCommands", () => ({ apiPickFile: vi.fn(() => Promise.resolve(null)) }));
vi.mock("../../state/confirmStore", () => ({ confirmAction: vi.fn(() => Promise.resolve(true)) }));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { confirmAction } = vi.mocked(await import("../../state/confirmStore"));
const { DbConnectionsView } = await import("./DbConnectionsView");
const { whereOf } = await import("../../lib/dbml/drivers");

const t = translate;

const staging: DbmlConnection = {
  id: "c1",
  name: "Staging",
  driver: "postgres",
  host: "db.internal",
  port: 5432,
  database: "shop",
  username: "reader",
  file_path: null,
  use_tls: true,
  created_at: "",
  updated_at: "",
};

beforeEach(() => {
  vi.clearAllMocks();
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
});

afterEach(() => {
  cleanup();
});

describe("DbConnectionsView", () => {
  it("opens straight into a new connection when none is saved, and saves it", async () => {
    api.dbmlListConnections.mockResolvedValueOnce([]).mockResolvedValueOnce([staging]);
    api.dbmlSaveConnection.mockResolvedValue(staging);
    render(<DbConnectionsView />);

    expect(await screen.findByText(t("dbconn.empty"))).toBeTruthy();
    const name = screen.getByPlaceholderText(t("dbml.db.namePlaceholder"));
    await userEvent.type(name, "Staging");
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.save") }));

    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(
      expect.objectContaining({ id: null, name: "Staging", driver: "postgres", password: null }),
    );
    // The saved connection is listed and stays open for editing, now with its id.
    expect(await screen.findByRole("button", { name: /Staging/ })).toBeTruthy();
    expect(screen.getByRole("button", { name: t("dbml.db.delete") })).toBeTruthy();
  });

  it("deletes the open connection after asking", async () => {
    api.dbmlListConnections.mockResolvedValueOnce([staging]).mockResolvedValueOnce([]);
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: /Staging/ }));
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.delete") }));

    expect(confirmAction).toHaveBeenCalled();
    expect(api.dbmlDeleteConnection).toHaveBeenCalledWith("c1");
    expect(await screen.findByText(t("dbconn.empty"))).toBeTruthy();
  });

  it("saves before testing, because the password is looked up by id", async () => {
    api.dbmlListConnections.mockResolvedValue([staging]);
    api.dbmlSaveConnection.mockResolvedValue(staging);
    render(<DbConnectionsView />);

    await userEvent.click(await screen.findByRole("button", { name: /Staging/ }));
    await userEvent.click(screen.getByRole("button", { name: t("dbml.db.test") }));

    expect(api.dbmlSaveConnection).toHaveBeenCalledWith(expect.objectContaining({ id: "c1" }));
    expect(api.dbmlTestConnection).toHaveBeenCalledWith("c1");
  });
});

describe("whereOf", () => {
  it("names the file for SQLite and host:port/database for a server", () => {
    expect(whereOf(staging)).toBe("db.internal:5432/shop");
    expect(whereOf({ ...staging, driver: "sqlite", file_path: "/data/app.db" })).toBe("/data/app.db");
  });
});
