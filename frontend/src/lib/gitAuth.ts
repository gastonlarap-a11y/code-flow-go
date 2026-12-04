import { translate } from "../state/languageStore";

/**
 * What git prints when a host wants credentials and nothing can supply them. CodeFlow runs git
 * without a terminal and hands it no credential of its own (GIT-033), so the user's credential
 * helper is the only source — and without one git tries to prompt and fails with one of these.
 */
const MISSING_CREDENTIALS = [
  /could not read Username for/i,
  /could not read Password for/i,
  /terminal prompts disabled/i,
];

export function isMissingCredentials(message: string): boolean {
  return MISSING_CREDENTIALS.some((pattern) => pattern.test(message));
}

/**
 * The message as git said it, followed by what to do about it when the failure is missing
 * credentials. Any other message comes back untouched.
 */
export function withCredentialHint(message: string): string {
  return isMissingCredentials(message) ? `${message}\n\n${translate("git.missingCredentialsHint")}` : message;
}
