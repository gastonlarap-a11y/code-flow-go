import { describe, expect, it } from "vitest";
import { isStoryUrl, storyUrlParam } from "./storyUrl";

describe("isStoryUrl", () => {
  it.each([
    "https://dev.azure.com/acme/Pagos/_workitems/edit/1234",
    "http://wiki.example.com/hu/42",
    "  https://example.com/hu  ",
  ])("accepts %s", (text) => {
    expect(isStoryUrl(text)).toBe(true);
  });

  it.each(["", "1234", "AB#1234", "dev.azure.com/acme", "file:///etc/hosts", "ftp://example.com/hu", "https://"])(
    "refuses %s",
    (text) => {
      expect(isStoryUrl(text)).toBe(false);
    },
  );
});

describe("storyUrlParam", () => {
  it("sends the trimmed address, or nothing for a blank field", () => {
    expect(storyUrlParam("  https://example.com/hu  ")).toBe("https://example.com/hu");
    expect(storyUrlParam("   ")).toBeNull();
  });
});
