import { describe, expect, it } from "vitest";
import { copyAs, toCsv, toInserts, toJson, toTsv } from "./copyAs";

const columns = ["id", "name"];
const rows = [["1", "Ana, \"la\" jefa"], ["2", null]];

describe("copyAs", () => {
  it("writes TSV with a header, null as empty, tabs and breaks flattened", () => {
    expect(toTsv(columns, [["1", "a\tb\nc"], ["2", null]])).toBe("id\tname\n1\ta b c\n2\t");
    expect(toTsv(columns, [["1", "x"]], false)).toBe("1\tx");
  });

  it("writes CSV quoting what needs it", () => {
    expect(toCsv(columns, rows)).toBe('id,name\r\n1,"Ana, ""la"" jefa"\r\n2,');
  });

  it("writes JSON objects keeping null", () => {
    expect(JSON.parse(toJson(columns, rows))).toEqual([
      { id: "1", name: 'Ana, "la" jefa' },
      { id: "2", name: null },
    ]);
  });

  it("writes one INSERT per row in the engine's quoting", () => {
    expect(toInserts({ schema: "public", name: "people" }, columns, [["1", "O'Hara"], ["2", null]], "postgres")).toBe(
      `INSERT INTO "public"."people" ("id", "name") VALUES ('1', 'O''Hara');\n` +
        `INSERT INTO "public"."people" ("id", "name") VALUES ('2', NULL);`,
    );
    expect(toInserts({ schema: "shop", name: "t" }, ["a"], [["1"]], "mysql")).toBe("INSERT INTO `shop`.`t` (`a`) VALUES ('1');");
    expect(toInserts({ schema: "dbo", name: "t" }, ["a"], [["1"]], "sqlserver")).toBe("INSERT INTO [dbo].[t] ([a]) VALUES ('1');");
    expect(toInserts({ schema: "main", name: "t" }, ["a"], [["1"]], "sqlite")).toBe(`INSERT INTO "t" ("a") VALUES ('1');`);
  });

  it("picks the format by name", () => {
    expect(copyAs("csv", { schema: "", name: "t" }, ["a"], [["1"]], "sqlite")).toBe("a\r\n1");
  });
});
