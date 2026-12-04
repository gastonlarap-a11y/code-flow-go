import { describe, expect, it } from "vitest";
import { isMissingCredentials, withCredentialHint } from "./gitAuth";
import { translate } from "../state/languageStore";

describe("withCredentialHint", () => {
  it.each([
    "Error: git clone failed: Cloning into '/x'...\nfatal: could not read Username for 'https://achsdev.visualstudio.com': Device not configured",
    "fatal: could not read Username for 'https://github.com': terminal prompts disabled",
    "fatal: could not read Password for 'https://u@host': Device not configured",
  ])("explains a missing credential: %s", (message) => {
    expect(isMissingCredentials(message)).toBe(true);
    expect(withCredentialHint(message)).toBe(`${message}\n\n${translate("git.missingCredentialsHint")}`);
  });

  it("leaves any other failure alone", () => {
    const message = "fatal: Authentication failed for 'https://host/repo/'";
    expect(withCredentialHint(message)).toBe(message);
  });
});
