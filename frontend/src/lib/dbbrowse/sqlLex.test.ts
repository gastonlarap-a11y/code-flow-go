import { describe, expect, it } from "vitest";
import { lex, statementAt, statementSpanAt } from "./sqlLex";

/** The offset of the `|` in a template, and the text without it. */
function at(template: string): [string, number] {
  const offset = template.indexOf("|");
  return [template.slice(0, offset) + template.slice(offset + 1), offset];
}

describe("lex", () => {
  it("skips comments and keeps strings, quoted names and words apart", () => {
    const { tokens } = lex(`SELECT 'a;b', "x y" -- c;\n/* d; */ FROM t;`, "postgres");
    expect(tokens.map((t) => [t.kind, t.text])).toEqual([
      ["word", "SELECT"],
      ["string", "'a;b'"],
      ["punct", ","],
      ["quoted", '"x y"'],
      ["word", "FROM"],
      ["word", "t"],
      ["punct", ";"],
    ]);
  });

  it("says when the text ends inside a string or a comment", () => {
    expect(lex("SELECT 'abc", "postgres").open).toBe("string");
    expect(lex("SELECT 1 -- note", "postgres").open).toBe("comment");
    expect(lex("SELECT /* x", "postgres").open).toBe("comment");
    expect(lex("SELECT 1", "postgres").open).toBeNull();
  });

  it("follows each engine's quoting", () => {
    expect(lex("SELECT [a;b] FROM t", "sqlserver").tokens[1]).toMatchObject({ kind: "quoted", text: "[a;b]" });
    expect(lex("SELECT `a;b`, 'it\\'s' FROM t", "mysql").tokens.map((t) => t.kind)).toEqual([
      "word", "quoted", "punct", "string", "word", "word",
    ]);
    expect(lex("SELECT $$a;b$$", "postgres").tokens[1]).toMatchObject({ kind: "string", text: "$$a;b$$" });
    // IRIS names its system schemas with a leading %.
    expect(lex("SELECT * FROM %Dictionary.ClassDefinition", "iris").tokens.map((t) => t.text)).toEqual([
      "SELECT", "*", "FROM", "%Dictionary", ".", "ClassDefinition",
    ]);
  });
});

describe("statementAt", () => {
  it("picks the statement the caret is in, as DataGrip runs it", () => {
    const [text, offset] = at("SELECT 1;\nSELECT |2;\nSELECT 3;");
    expect(statementAt(text, offset, "postgres")?.text).toBe("SELECT 2");
  });

  it("takes the statement before when the caret sits after its semicolon", () => {
    const [text, offset] = at("SELECT 1;|\n\nSELECT 2;");
    expect(statementAt(text, offset, "postgres")?.text).toBe("SELECT 1");
    const [blank, inBlank] = at("SELECT 1;\n|\nSELECT 2;");
    expect(statementAt(blank, inBlank, "postgres")?.text).toBe("SELECT 1");
  });

  it("does not cut at a semicolon inside a string or a comment", () => {
    const [text, offset] = at("SELECT 'a;b' -- x;\n FROM t|;\nSELECT 2");
    expect(statementAt(text, offset, "postgres")?.text).toBe("SELECT 'a;b' -- x;\n FROM t");
  });

  it("answers null for a script with nothing in it", () => {
    expect(statementAt("  ;\n -- nada\n", 2, "postgres")).toBeNull();
  });
});

describe("statementSpanAt", () => {
  it("spans from the semicolon before to the one after, even an empty new statement", () => {
    const [text, offset] = at("SELECT 1;\nSEL|");
    const span = statementSpanAt(text, offset, "postgres");
    expect(text.slice(span.start, span.end)).toBe("\nSEL");
  });
});
