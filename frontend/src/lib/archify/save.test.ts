import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Project } from "../../types/domain";

vi.mock("../ipc/commands", () => ({}));

const { useDiagramStore } = await import("../../state/diagramStore");
const { useUiStore } = await import("../../state/uiStore");
const { useWorkspaceStore } = await import("../../state/workspaceStore");
const { showArchifyDocument } = await import("./save");

const shop = { id: "p1", workspace_id: "w1", name: "shop", local_path: "/repo" } as Project; // only what this reads
const blog = { id: "p2", workspace_id: "w1", name: "blog", local_path: "/blog" } as Project;

beforeEach(() => {
  useDiagramStore.getState().reset();
  useDiagramStore.setState({ pendingOpen: null });
  useUiStore.setState({ activeView: "codemap" });
  useWorkspaceStore.setState({ activeWorkspaceId: "w1", activeProjectId: "p1", projectsByWorkspace: { w1: [shop, blog] } });
});

describe("showArchifyDocument", () => {
  it("opens a document of the project on screen in the diagram editor", () => {
    showArchifyDocument("/repo", "codemap/checkout-sequence.archify.json");

    expect(useDiagramStore.getState().pendingOpen).toBe("codemap/checkout-sequence.archify.json");
    expect(useUiStore.getState().activeView).toBe("diagram");
  });

  // A model's diagram is ready minutes after it was asked for (ARCHIFY-007): by then the person
  // may be in another project, where its path names nothing — or another document.
  it("leaves the person where they are when the document is another project's", () => {
    useWorkspaceStore.setState({ activeProjectId: "p2" });
    showArchifyDocument("/repo", "codemap/checkout-sequence.archify.json");

    expect(useDiagramStore.getState().pendingOpen).toBeNull();
    expect(useUiStore.getState().activeView).toBe("codemap");
  });
});
