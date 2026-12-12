// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { translate } from "../../state/languageStore";
import type { ArchifyRendered, ArchifyStaleness, Project } from "../../types/domain";
import { chooseOption, openSelect } from "../common/selectTesting";

vi.mock("../../lib/monacoEditor", () => ({ Editor: () => null, OVERFLOW_SAFE_OPTIONS: {}, monaco: {} }));
vi.mock("../../lib/ipc/apiCommands", () => ({ apiPickFile: vi.fn(), apiReadTextFile: vi.fn() }));
vi.mock("../../lib/ipc/commands", () => ({
  diagramListDocuments: vi.fn(() => Promise.resolve(["codemap/shop-class.archify.json"])),
  diagramDeleteDocument: vi.fn(() => Promise.resolve()),
  archifyStale: vi.fn((_root: string, paths: readonly string[]) =>
    Promise.resolve(paths.map((path): ArchifyStaleness => ({ path, state: "current", revision: "7205a7b926394034fbc08776d0de460f5023d698", cited: 2, changed: [] }))),
  ),
  pickFolderIn: vi.fn(() => Promise.resolve<string | null>(null)),
  listDir: vi.fn(() => Promise.reject(new Error("no such folder"))),
  createDir: vi.fn(() => Promise.resolve()),
  createFile: vi.fn(() => Promise.resolve()),
  writeFileText: vi.fn(() => Promise.resolve()),
  movePath: vi.fn((_root: string, from: string, destDir: string) => Promise.resolve(`${destDir}/${from.slice(from.lastIndexOf("/") + 1)}`)),
  archifyClassDiagram: vi.fn(() => Promise.resolve({ document: '{"diagram_type":"class"}', title: "shop — classes", types: 3, omitted: 0 })),
  archifyStatus: vi.fn(() => Promise.resolve({ installed: true, version: "3.1.0", has_class: true, install: "" })),
  archifyRender: vi.fn(
    (_root: string, path: string): Promise<ArchifyRendered> =>
      Promise.resolve({ view_url: `/archify-view/${path.includes("sequence") ? "b" : "a"}.html`, html_path: "/data/x.html", report: "" }),
  ),
}));

const api = vi.mocked(await import("../../lib/ipc/commands"));
const { useDiagramStore } = await import("../../state/diagramStore");
const { useArchifyStore } = await import("../../state/archifyStore");
const { useWorkspaceStore } = await import("../../state/workspaceStore");
const { useConfirmStore } = await import("../../state/confirmStore");
const { useUiStore } = await import("../../state/uiStore");
const { DiagramView } = await import("./DiagramView");

const project = { id: "p1", workspace_id: "w1", name: "shop", local_path: "/repo" } as Project; // only what the view reads

beforeEach(() => {
  vi.clearAllMocks();
  useDiagramStore.getState().reset();
  useArchifyStore.getState().close();
  useArchifyStore.setState({ stale: {}, staleRoot: null });
  useConfirmStore.setState({ request: null });
  useUiStore.setState({ activeView: "diagram" });
  // A test that changes what the folder holds changes it for itself only.
  api.diagramListDocuments.mockResolvedValue(["codemap/shop-class.archify.json"]);
  // jsdom has neither; the select's menu and the tooltips of the bar's buttons use them.
  HTMLElement.prototype.showPopover = () => {};
  HTMLElement.prototype.hidePopover = () => {};
  Element.prototype.scrollIntoView = () => {};
  useWorkspaceStore.setState({ activeWorkspaceId: "w1", activeProjectId: "p1", projectsByWorkspace: { w1: [project] } });
});

afterEach(() => {
  cleanup();
});

describe("DiagramView", () => {
  it("opens a document another module hands over while the view is already mounted", async () => {
    useDiagramStore.getState().openWhenShown("codemap/shop-class.archify.json");
    render(<DiagramView />);
    await vi.waitFor(() => expect(useArchifyStore.getState().page?.view_url).toBe("/archify-view/a.html"));

    // The code map writes a second document after this first visit, and hands it over.
    api.diagramListDocuments.mockResolvedValue(["codemap/shop-class.archify.json", "codemap/checkout-sequence.archify.json"]);
    act(() => useDiagramStore.getState().openWhenShown("codemap/checkout-sequence.archify.json"));

    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBe("codemap/checkout-sequence.archify.json"));
    await vi.waitFor(() => expect(screen.getByTitle(translate("diagram.archify.frameTitle")).getAttribute("src")).toContain("/archify-view/b.html"));
    expect(useDiagramStore.getState().pendingOpen).toBeNull();
    expect(useDiagramStore.getState().documents).toContain("codemap/checkout-sequence.archify.json");
  });

  it("deletes the open document only after asking, and goes back to the list", async () => {
    useDiagramStore.getState().openWhenShown("codemap/shop-class.archify.json");
    render(<DiagramView />);
    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json"));

    const remove = screen.getByRole("button", { name: translate("diagram.deleteDocument") });
    await userEvent.click(remove);
    await vi.waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
    expect(useConfirmStore.getState().request?.message).toBe(translate("diagram.deleteConfirm", { name: "shop-class.archify.json" }));

    // Cancelled: nothing leaves the disk and the document stays open.
    act(() => useConfirmStore.getState().respond(null));
    expect(api.diagramDeleteDocument).not.toHaveBeenCalled();
    expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json");

    await userEvent.click(remove);
    await vi.waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
    api.diagramListDocuments.mockResolvedValue([]);
    act(() => useConfirmStore.getState().respond("confirm"));

    await vi.waitFor(() => expect(api.diagramDeleteDocument).toHaveBeenCalledWith("/repo", "codemap/shop-class.archify.json"));
    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBeNull());
    await vi.waitFor(() => expect(useDiagramStore.getState().documents).toEqual([]));
    expect((screen.getByRole("button", { name: translate("diagram.deleteDocument") }) as HTMLButtonElement).disabled).toBe(true);
  });

  it("keeps the document open when it could not be deleted", async () => {
    useDiagramStore.getState().openWhenShown("codemap/shop-class.archify.json");
    render(<DiagramView />);
    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json"));

    api.diagramDeleteDocument.mockRejectedValueOnce(new Error("deleting codemap/shop-class.archify.json: permission denied"));
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.deleteDocument") }));
    await vi.waitFor(() => expect(useConfirmStore.getState().request).not.toBeNull());
    act(() => useConfirmStore.getState().respond("confirm"));

    await vi.waitFor(() => expect(api.diagramDeleteDocument).toHaveBeenCalled());
    expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json");
  });

  it("moves the open document into a folder that does not exist yet, and opens it from there", async () => {
    useDiagramStore.getState().openWhenShown("codemap/shop-class.archify.json");
    render(<DiagramView />);
    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json"));

    await userEvent.click(screen.getByRole("button", { name: translate("diagram.moveDocument") }));
    const folder = screen.getByRole("combobox", { name: translate("diagram.destination.label") });
    expect((folder as HTMLInputElement).value).toBe("codemap");
    await userEvent.clear(folder);
    await userEvent.type(folder, "docs/arquitectura");
    api.diagramListDocuments.mockResolvedValue(["docs/arquitectura/shop-class.archify.json"]);
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.move") }));

    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBe("docs/arquitectura/shop-class.archify.json"));
    expect(api.createDir).toHaveBeenCalledWith("/repo", "docs/arquitectura");
    expect(api.movePath).toHaveBeenCalledWith("/repo", "codemap/shop-class.archify.json", "docs/arquitectura");
  });

  // `move_path` answers a move to the folder it is in as a success: the button is off instead.
  it("has nothing to move while the folder is the one the document is already in", async () => {
    useDiagramStore.getState().openWhenShown("codemap/shop-class.archify.json");
    render(<DiagramView />);
    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json"));

    await userEvent.click(screen.getByRole("button", { name: translate("diagram.moveDocument") }));
    const move = screen.getByRole("button", { name: translate("diagram.move") }) as HTMLButtonElement;
    expect(move.disabled).toBe(true);

    const folder = screen.getByRole("combobox", { name: translate("diagram.destination.label") });
    await userEvent.type(folder, "/"); // the same folder, spelled with a slash at its end
    expect(move.disabled).toBe(true);
    await userEvent.type(folder, "viejos");
    expect(move.disabled).toBe(false);
    expect(api.movePath).not.toHaveBeenCalled();
  });

  // DIAG-021: the picker never reads `build`, `dist`, `node_modules`…, so a document put there
  // would be written and then be nowhere to be found.
  it("refuses a folder the picker never reads, when moving and when making, and writes nothing", async () => {
    useDiagramStore.getState().openWhenShown("codemap/shop-class.archify.json");
    render(<DiagramView />);
    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json"));

    await userEvent.click(screen.getByRole("button", { name: translate("diagram.moveDocument") }));
    const destination = screen.getByRole("combobox", { name: translate("diagram.destination.label") });
    await userEvent.clear(destination);
    await userEvent.type(destination, "docs/build");
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.move") }));
    expect(screen.getByRole("alert").textContent).toBe(translate("diagram.error.unlisted"));
    expect(api.createDir).not.toHaveBeenCalled();
    expect(api.movePath).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.cancel") }));
    // The dialog hands focus back to what opened it a moment after closing; a list opened before
    // that would lose focus and close.
    await vi.waitFor(() =>
      expect(document.activeElement).toBe(screen.getByRole("button", { name: translate("diagram.moveDocument") })),
    );

    // Chosen in the system's dialog, it is refused the same way.
    await chooseOption(screen.getByRole("combobox", { name: translate("diagram.new.action") }), translate("diagram.new.blank"));
    const name = screen.getByRole("textbox", { name: new RegExp(translate("diagram.nameLabel")) });
    await userEvent.type(name, "alta-cliente");
    api.pickFolderIn.mockResolvedValueOnce("/repo/dist/docs");
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.destination.pick") }));
    await vi.waitFor(() =>
      expect((screen.getByRole("combobox", { name: translate("diagram.destination.label") }) as HTMLInputElement).value).toBe("dist/docs"),
    );
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.create") }));
    expect(screen.getByRole("alert").textContent).toBe(translate("diagram.error.unlisted"));

    // And typed into the name, which has always been a way to name a folder (DIAG-018).
    await userEvent.clear(screen.getByRole("combobox", { name: translate("diagram.destination.label") }));
    await userEvent.clear(name);
    await userEvent.type(name, "node_modules/alta-cliente");
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.create") }));
    expect((await screen.findByRole("alert")).textContent).toBe(translate("diagram.error.unlisted"));
    expect(api.createFile).not.toHaveBeenCalled();
  });

  it("says in the dialog what the move was refused for, and moves nothing", async () => {
    useDiagramStore.getState().openWhenShown("codemap/shop-class.archify.json");
    render(<DiagramView />);
    await vi.waitFor(() => expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json"));

    await userEvent.click(screen.getByRole("button", { name: translate("diagram.moveDocument") }));
    const folder = screen.getByRole("combobox", { name: translate("diagram.destination.label") });
    await userEvent.clear(folder);
    await userEvent.type(folder, "docs");
    api.listDir.mockResolvedValueOnce([]); // the folder is there: nothing to create
    api.movePath.mockRejectedValueOnce(new Error("shop-class.archify.json already exists here"));
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.move") }));

    expect((await screen.findByRole("alert")).textContent).toBe("shop-class.archify.json already exists here");
    expect(api.createDir).not.toHaveBeenCalled();
    expect(useArchifyStore.getState().path).toBe("codemap/shop-class.archify.json");
  });

  it("makes a blank diagram in the folder chosen in the system's dialog, and refuses one outside the project", async () => {
    render(<DiagramView />);
    await vi.waitFor(() => expect(useDiagramStore.getState().documents).toHaveLength(1));

    await chooseOption(screen.getByRole("combobox", { name: translate("diagram.new.action") }), translate("diagram.new.blank"));
    await userEvent.type(screen.getByRole("textbox", { name: new RegExp(translate("diagram.nameLabel")) }), "alta-cliente");

    api.pickFolderIn.mockResolvedValueOnce("/elsewhere/docs");
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.destination.pick") }));
    expect((await screen.findByRole("alert")).textContent).toBe(translate("diagram.destination.outside"));

    api.pickFolderIn.mockResolvedValueOnce("/repo/docs/procesos");
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.destination.pick") }));
    await vi.waitFor(() =>
      expect((screen.getByRole("combobox", { name: translate("diagram.destination.label") }) as HTMLInputElement).value).toBe("docs/procesos"),
    );
    expect(api.pickFolderIn).toHaveBeenCalledWith("/repo");

    await userEvent.click(screen.getByRole("button", { name: translate("diagram.create") }));
    await vi.waitFor(() => expect(api.createFile).toHaveBeenCalledWith("/repo", "docs/procesos/alta-cliente.mmd"));
    await vi.waitFor(() => expect(useDiagramStore.getState().activePath).toBe("docs/procesos/alta-cliente.mmd"));
  });

  it("draws a class diagram from New, of the whole repository when nothing is named", async () => {
    render(<DiagramView />);
    await vi.waitFor(() => expect(useDiagramStore.getState().documents).toHaveLength(1));

    await chooseOption(screen.getByRole("combobox", { name: translate("diagram.new.action") }), translate("diagram.new.classes"));
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.classes.run") }));

    await vi.waitFor(() => expect(api.archifyClassDiagram).toHaveBeenCalledWith("/repo", "", "en"));
    // `shop-class` is taken by the document already there.
    await vi.waitFor(() => expect(api.createFile).toHaveBeenCalledWith("/repo", "codemap/shop-class-2.archify.json"));
  });

  // What the backend refuses is said in the dialog, so it cannot be closed before it answers.
  it("keeps the class diagram's dialog while it draws, and says in it what was refused", async () => {
    render(<DiagramView />);
    await vi.waitFor(() => expect(useDiagramStore.getState().documents).toHaveLength(1));
    let refuse: (reason: Error) => void = () => {};
    api.archifyClassDiagram.mockReturnValueOnce(new Promise((_resolve, reject) => (refuse = reject)));

    await chooseOption(screen.getByRole("combobox", { name: translate("diagram.new.action") }), translate("diagram.new.classes"));
    await userEvent.click(screen.getByRole("button", { name: translate("diagram.classes.run") }));

    const cancel = screen.getByRole("button", { name: translate("diagram.cancel") }) as HTMLButtonElement;
    await vi.waitFor(() => expect(cancel.disabled).toBe(true));
    await userEvent.keyboard("{Escape}");
    expect(screen.getByRole("button", { name: translate("diagram.classes.run") })).toBeTruthy();

    await act(async () => {
      refuse(new Error("no types in the repository"));
      await Promise.resolve();
    });
    expect((await screen.findByRole("alert")).textContent).toBe("no types in the repository");
    expect(cancel.disabled).toBe(false);
  });

  it("marks in the picker the documents whose cited code changed, before any is opened", async () => {
    api.diagramListDocuments.mockResolvedValue(["checkout.mmd", "codemap/shop-class.archify.json", "codemap/orders-sequence.archify.json"]);
    api.archifyStale.mockResolvedValueOnce([
      { path: "codemap/shop-class.archify.json", state: "stale", revision: "7205a7b926394034fbc08776d0de460f5023d698", cited: 3, changed: ["api/orders.go"] },
      { path: "codemap/orders-sequence.archify.json", state: "current", revision: "7205a7b926394034fbc08776d0de460f5023d698", cited: 2, changed: [] },
    ]);
    render(<DiagramView />);

    // Only the Archify documents are asked about: a Mermaid file pins no commit.
    await vi.waitFor(() =>
      expect(api.archifyStale).toHaveBeenCalledWith("/repo", ["codemap/shop-class.archify.json", "codemap/orders-sequence.archify.json"]),
    );
    await openSelect(screen.getByRole("combobox", { name: translate("diagram.documentPicker") }));
    expect(await screen.findByRole("option", { name: translate("diagram.archify.staleMark", { name: "shop-class.archify.json" }) })).toBeTruthy();
    expect(screen.getByRole("option", { name: "orders-sequence.archify.json" })).toBeTruthy();
    expect(screen.getByRole("option", { name: "checkout.mmd" })).toBeTruthy();
  });

  it("asks again whether the code moved each time it is shown, and when the window comes back while it is", async () => {
    useUiStore.setState({ activeView: "home" });
    render(<DiagramView />);
    await vi.waitFor(() => expect(useDiagramStore.getState().documents).toHaveLength(1));
    // Mounted behind another view: nothing to mark yet, so nothing is asked.
    expect(api.archifyStale).not.toHaveBeenCalled();

    act(() => useUiStore.setState({ activeView: "diagram" }));
    await vi.waitFor(() => expect(api.archifyStale).toHaveBeenCalledTimes(1));

    // A file edited in another app: the window's focus is when this view learns of it.
    act(() => void window.dispatchEvent(new Event("focus")));
    await vi.waitFor(() => expect(api.archifyStale).toHaveBeenCalledTimes(2));

    act(() => useUiStore.setState({ activeView: "home" }));
    act(() => void window.dispatchEvent(new Event("focus")));
    expect(api.archifyStale).toHaveBeenCalledTimes(2);
  });
});
