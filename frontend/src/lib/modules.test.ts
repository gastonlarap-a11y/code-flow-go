import { describe, expect, it } from "vitest";
import {
  APP_MODULES,
  MODULE_ORDER,
  NAV_GROUPS,
  REACHABLE_MODULES,
  availableInGroup,
  groupOf,
  moduleById,
} from "./modules";

describe("module registry", () => {
  it("lists Home first and ungrouped, and every other reachable module under a heading", () => {
    expect(APP_MODULES[0].id).toBe("home");
    expect(groupOf(moduleById("home"))).toBeNull();
    for (const module of REACHABLE_MODULES.filter((m) => m.id !== "home")) {
      expect(groupOf(module), module.id).not.toBeNull();
    }
  });

  it("keeps the registry in heading order, so the view cycle walks the sidebar top to bottom", () => {
    const rank = (id: (typeof MODULE_ORDER)[number]) => {
      const group = groupOf(moduleById(id));
      return group === null ? -1 : NAV_GROUPS.indexOf(group);
    };
    const ranks = MODULE_ORDER.map(rank);
    expect(ranks).toEqual([...ranks].sort((a, b) => a - b));
  });

  it("files each module under the heading its purpose names", () => {
    const ids = (group: (typeof NAV_GROUPS)[number]) => availableInGroup(group, true).map((m) => m.id);
    expect(ids("code")).toEqual(["graph", "changes", "review", "editor", "workitems"]);
    expect(ids("design")).toEqual(["dbml", "diagram", "codemap"]);
    expect(ids("tools")).toEqual(["api", "dbconnections"]);
  });

  it("keeps the database connections reachable without a workspace or a project", () => {
    // `app` is what App.tsx renders before either exists; a connection belongs to the machine.
    expect(moduleById("dbconnections").scope).toBe("app");
  });

  it("drops the history views from a folder that is not a git repository", () => {
    expect(availableInGroup("code", false).map((m) => m.id)).toEqual(["editor", "workitems"]);
    // Still resolving keeps everything listed, so the navigation does not flicker.
    expect(availableInGroup("code", null).map((m) => m.id)).toContain("graph");
  });
});
