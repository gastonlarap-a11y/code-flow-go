import { describe, expect, it } from "vitest";
import { hasSchemas, isChecked, pickOf, shownNames, toggle, wireOf } from "./schemaPick";

describe("schemaPick (DBB-015)", () => {
  const listed = ["app", "Ens", "SQLUser"];

  it("reads [] as every schema, and back", () => {
    expect(pickOf([])).toBe("all");
    expect(pickOf(["app"])).toEqual(["app"]);
    expect(wireOf("all")).toEqual([]);
    expect(wireOf(["app"])).toEqual(["app"]);
  });

  it("cannot save a pick with nothing checked", () => {
    expect(wireOf([])).toBeNull();
  });

  it("unchecking one of every schema keeps the rest", () => {
    expect(toggle("all", "Ens", listed)).toEqual(["app", "SQLUser"]);
    expect(isChecked(["app"], "Ens")).toBe(false);
    expect(isChecked("all", "Ens")).toBe(true);
  });

  it("checking the last one left out is every schema again", () => {
    expect(toggle(["app", "SQLUser"], "Ens", listed)).toBe("all");
  });

  it("shows a picked schema no longer listed, so it can be unchecked", () => {
    expect(shownNames(listed, ["gone", "app"])).toEqual(["app", "Ens", "gone", "SQLUser"]);
  });

  it("offers a pick only where there is more than one schema", () => {
    expect(hasSchemas("iris")).toBe(true);
    expect(hasSchemas("postgres")).toBe(true);
    expect(hasSchemas("sqlserver")).toBe(true);
    expect(hasSchemas("mysql")).toBe(false);
    expect(hasSchemas("sqlite")).toBe(false);
  });
});
