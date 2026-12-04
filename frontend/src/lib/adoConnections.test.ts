import { beforeEach, describe, expect, it, vi } from "vitest";

// The one module that reaches Go.
vi.mock("./ipc/commands", () => ({
  getSetting: vi.fn(() => Promise.resolve(null)),
  setSetting: vi.fn(() => Promise.resolve()),
  hasAdoPat: vi.fn(() => Promise.resolve(false)),
  setAdoPat: vi.fn(() => Promise.resolve()),
  deleteAdoPat: vi.fn(() => Promise.resolve()),
  renameAdoPat: vi.fn(() => Promise.resolve()),
}));

const api = vi.mocked(await import("./ipc/commands"));
const { addAdoConnection, adoEditProblem, editAdoConnection } = await import("./adoConnections");

const saved = [{ org: "Achsdev" }, { org: "personal" }];

beforeEach(() => vi.clearAllMocks());

describe("adoEditProblem", () => {
  it.each([
    ["", "emptyOrg"],
    ["PERSONAL", "duplicateOrg"],
    ["achsdev", null],
    ["Achsdev", null],
    ["other", null],
  ])("renaming Achsdev to %j → %s", (to, want) => {
    expect(adoEditProblem(saved, "Achsdev", to)).toBe(want);
  });
});

describe("editAdoConnection", () => {
  it("renames inside the keychain and keeps the token when none is typed", async () => {
    const next = await editAdoConnection(saved, { from: "Achsdev", to: "achsdev", pat: "  " });
    expect(api.renameAdoPat).toHaveBeenCalledWith("Achsdev", "achsdev");
    expect(api.setAdoPat).not.toHaveBeenCalled();
    expect(next).toEqual([{ org: "achsdev" }, { org: "personal" }]);
    expect(api.setSetting).toHaveBeenCalledWith("ado_connections", JSON.stringify(next));
  });

  it("replaces only the token when the name is unchanged", async () => {
    await editAdoConnection(saved, { from: "Achsdev", to: "Achsdev", pat: "new-token" });
    expect(api.renameAdoPat).not.toHaveBeenCalled();
    expect(api.setAdoPat).toHaveBeenCalledWith("Achsdev", "new-token");
  });

  it("accepts a pasted organisation URL", async () => {
    await editAdoConnection(saved, { from: "Achsdev", to: "https://dev.azure.com/contoso/", pat: "" });
    expect(api.renameAdoPat).toHaveBeenCalledWith("Achsdev", "contoso");
  });

  it("refuses a name another connection holds, touching nothing", async () => {
    await expect(editAdoConnection(saved, { from: "Achsdev", to: "Personal", pat: "x" })).rejects.toThrow(
      "duplicateOrg",
    );
    expect(api.renameAdoPat).not.toHaveBeenCalled();
    expect(api.setAdoPat).not.toHaveBeenCalled();
    expect(api.setSetting).not.toHaveBeenCalled();
  });
});

describe("addAdoConnection", () => {
  it("replaces the same organisation in other capitals and drops its token", async () => {
    const next = await addAdoConnection(saved, "achsdev", "tok");
    expect(api.setAdoPat).toHaveBeenCalledWith("achsdev", "tok");
    expect(api.deleteAdoPat).toHaveBeenCalledWith("Achsdev");
    expect(next).toEqual([{ org: "personal" }, { org: "achsdev" }]);
  });

  it("re-saving the exact name deletes nothing", async () => {
    await addAdoConnection(saved, "Achsdev", "tok");
    expect(api.deleteAdoPat).not.toHaveBeenCalled();
  });
});
