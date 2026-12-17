import { describe, expect, it } from "vitest";
import { deniedFolder, FOLDER_ACCESS_DENIED } from "./folderAccess";

describe("deniedFolder", () => {
  it("keeps the marker byte-exact, trailing space included", () => {
    expect(FOLDER_ACCESS_DENIED).toBe("FOLDER_ACCESS_DENIED: ");
  });

  it("returns the folder from the backend's message", () => {
    expect(deniedFolder("FOLDER_ACCESS_DENIED: /Users/me/Documents/Git/ui-kit")).toBe(
      "/Users/me/Documents/Git/ui-kit",
    );
  });

  it("finds the marker behind the Error prefix an invoke rejection carries", () => {
    expect(deniedFolder(new Error("FOLDER_ACCESS_DENIED: /Users/me/Documents/a b"))).toBe("/Users/me/Documents/a b");
  });

  it("is null for any other failure, including the raw EPERM it replaces", () => {
    expect(deniedFolder(new Error("open /Users/me/Documents/x: operation not permitted"))).toBeNull();
    expect(deniedFolder("FOLDER_ACCESS_DENIED:/no/space")).toBeNull();
    expect(deniedFolder("FOLDER_ACCESS_DENIED: ")).toBeNull();
    expect(deniedFolder(undefined)).toBeNull();
  });
});
