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
import { en } from "./i18n/en";
import { es } from "./i18n/es";

describe("module registry", () => {
  it("lists Home first and ungrouped, and every other reachable module under a heading", () => {
    expect(APP_MODULES[0].id).toBe("home");
    expect(groupOf(moduleById("home"))).toBeNull();
    for (const module of REACHABLE_MODULES.filter((m) => m.id !== "home")) {
      expect(groupOf(module), module.id).not.toBeNull();
    }
  });

  it("keeps the registry in heading order, so the view cycle walks the navigation in the order it is drawn", () => {
    const rank = (id: (typeof MODULE_ORDER)[number]) => {
      const group = groupOf(moduleById(id));
      return group === null ? -1 : NAV_GROUPS.indexOf(group);
    };
    const ranks = MODULE_ORDER.map(rank);
    expect(ranks).toEqual([...ranks].sort((a, b) => a - b));
  });

  it("files each module under the heading its purpose names", () => {
    const ids = (group: (typeof NAV_GROUPS)[number]) => availableInGroup(group, true).map((m) => m.id);
    expect(ids("code")).toEqual(["graph", "changes", "review", "editor"]);
    expect(ids("design")).toEqual(["dbml", "diagram", "codemap"]);
    expect(ids("tools")).toEqual(["agents", "api", "dbconnections"]);
  });

  it("keeps the database connections with the workspace, reachable without a project", () => {
    // `workspace` is what App.tsx renders with a workspace and no repository; a connection belongs
    // to the workspace, as the API client's collections do (15-dbml.md DBML-023).
    expect(moduleById("dbconnections").scope).toBe("workspace");
    expect(moduleById("dbconnections").scope).toBe(moduleById("api").scope);
  });

  it("drops the history views from a folder that is not a git repository", () => {
    expect(availableInGroup("code", false).map((m) => m.id)).toEqual(["editor"]);
    // Still resolving keeps everything listed, so the navigation does not flicker.
    expect(availableInGroup("code", null).map((m) => m.id)).toContain("graph");
  });

  // Eight tabs share one row above the view, beside an open AI panel on a laptop: ten characters a
  // word is what lets them, in the wider of the two languages.
  it("keeps every tab's word to one short word in both languages", () => {
    for (const module of APP_MODULES) {
      for (const [locale, strings] of [["en", en], ["es", es]] as const) {
        const word = strings[module.shortLabelKey];
        expect(word.length, `${locale} ${module.id}: "${word}"`).toBeLessThanOrEqual(10);
        expect(word, `${locale} ${module.id}`).not.toContain(" ");
      }
    }
  });
});
