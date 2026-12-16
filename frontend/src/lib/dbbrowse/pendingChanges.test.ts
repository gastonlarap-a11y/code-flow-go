import { describe, expect, it } from "vitest";
import type { DbPage } from "../../types/domain";
import {
  NO_CHANGES, addInsert, changeCount, isEmpty, removeInsert, setCell, setInsertCell, shownValue, toChanges, toggleDelete,
} from "./pendingChanges";

const page: DbPage = {
  columns: [
    { name: "id", type: "integer", editable: true },
    { name: "name", type: "text", editable: true },
  ],
  rows: [["1", "Ana"], ["2", null]],
  has_more: false,
  key_columns: ["id"],
  read_only: false,
  read_only_reason: null,
};

describe("pendingChanges", () => {
  it("records an edit and forgets it when set back to what was loaded", () => {
    let p = setCell(NO_CHANGES, 0, "name", "Ann", "Ana");
    expect(shownValue(p, page, 0, "name")).toBe("Ann");
    expect(changeCount(p)).toBe(1);
    p = setCell(p, 0, "name", "Ana", "Ana");
    expect(isEmpty(p)).toBe(true);
  });

  it("sets a cell to null, which is not the same as empty", () => {
    const p = setCell(NO_CHANGES, 0, "name", null, "Ana");
    expect(shownValue(p, page, 0, "name")).toBeNull();
    expect(toChanges(p, page).updates).toEqual([{ key: { id: "1" }, set: { name: null } }]);
  });

  it("adds, fills and removes new rows", () => {
    let p = addInsert(addInsert(NO_CHANGES));
    p = setInsertCell(p, 1, "name", "Eva");
    expect(p.inserts).toEqual([{}, { name: "Eva" }]);
    p = removeInsert(p, 0);
    expect(p.inserts).toEqual([{ name: "Eva" }]);
  });

  it("marks a row for deletion, dropping its edits, and unmarks it", () => {
    let p = toggleDelete(setCell(NO_CHANGES, 1, "name", "x", null), 1);
    expect(p.edits).toEqual({});
    expect(toChanges(p, page).deletes).toEqual([{ key: { id: "2" } }]);
    p = toggleDelete(p, 1);
    expect(isEmpty(p)).toBe(true);
  });

  it("picks each row out by its key as loaded, even when the key itself is edited", () => {
    const p = setCell(NO_CHANGES, 0, "id", "100", "1");
    expect(toChanges(p, page).updates).toEqual([{ key: { id: "1" }, set: { id: "100" } }]);
  });
});
