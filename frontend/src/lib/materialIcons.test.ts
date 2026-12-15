import { beforeAll, describe, expect, it } from "vitest";
import { materialIconFor, materialIconsLoaded, materialIconsReady } from "./materialIcons";

describe("materialIconFor", () => {
  beforeAll(() => materialIconsLoaded);

  it("has the manifest once it has loaded", () => {
    expect(materialIconsReady()).toBe(true);
  });

  it("gives a known folder its own icon, open and closed", () => {
    expect(materialIconFor("frontend/src", { dir: true })).toBe("folder-src.svg");
    expect(materialIconFor("frontend/src", { dir: true, expanded: true })).toBe("folder-src-open.svg");
    expect(materialIconFor(".github", { dir: true })).toBe("folder-github.svg");
  });

  it("matches a folder's name whatever its case", () => {
    expect(materialIconFor("Docs", { dir: true })).toBe("folder-docs.svg");
  });

  it("gives any other folder the plain one", () => {
    expect(materialIconFor("a/whatever", { dir: true })).toBe("folder.svg");
    expect(materialIconFor("a/whatever", { dir: true, expanded: true })).toBe("folder-open.svg");
    expect(materialIconFor("", { dir: true })).toBe("folder.svg");
  });

  it("reads a file's exact name before its extension", () => {
    expect(materialIconFor("frontend/package.json")).toBe("nodejs.svg");
    expect(materialIconFor("Dockerfile")).toBe("docker.svg");
    expect(materialIconFor("x/tsconfig.json")).toBe("tsconfig.svg");
  });

  it("reads a key that carries the parent folder", () => {
    expect(materialIconFor("repo/.config/stylelintrc")).toBe(materialIconFor(".stylelintrc"));
  });

  it("tries the longest extension first", () => {
    expect(materialIconFor("src/a.ts")).toBe("typescript.svg");
    expect(materialIconFor("src/types.d.ts")).toBe("typescript-def.svg");
    expect(materialIconFor("src/App.tsx")).toBe("react_ts.svg");
  });

  it("reads a hidden file's name as an extension when no exact name matches", () => {
    expect(materialIconFor(".env")).toBe("tune.svg");
    expect(materialIconFor(".gitignore")).toBe("git.svg");
  });

  it("gives a .dbml schema the database icon the theme lacks", () => {
    expect(materialIconFor("schema.dbml")).toBe("database.svg");
  });

  it("uses the light variant in the light mode", () => {
    expect(materialIconFor("pnpm-lock.yaml")).toBe("pnpm.svg");
    expect(materialIconFor("pnpm-lock.yaml", { light: true })).toBe("pnpm_light.svg");
    expect(materialIconFor("x.ts", { light: true })).toBe("typescript.svg");
  });

  it("falls back to the plain file", () => {
    expect(materialIconFor("notes.unknownext")).toBe("file.svg");
    expect(materialIconFor("Makefile.bak.zzz")).toBe("file.svg");
    expect(materialIconFor("")).toBe("file.svg");
  });
});
