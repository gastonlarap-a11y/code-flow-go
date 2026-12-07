import { useCallback, useEffect, useMemo, useState } from "react";
import { getWorkspacePrompt, setWorkspacePrompt } from "../ipc/commands";
import { AGENT_ALLOWED_KIND, PROTECTED_COMMANDS_KIND, parseAllowed, protectedPatterns, withAllowedLines } from "./allowed";

/** The workspace's two lists as a task's detail reads them, and the way to add to the first. */
export interface WorkspaceRules {
  /** What the workspace allows its agents without asking, as rules (TASK-040). */
  rules: string[];
  /** Its protected commands, as patterns (AGT-030). */
  patterns: string[];
  /**
   * Adds lines to the allowed list and answers whether they were all rules; false leaves the list
   * as it was. A list that could not be read or written throws, for the caller to say where the
   * person is looking.
   */
  allow: (lines: readonly string[]) => Promise<boolean>;
}

/**
 * The lists a refusal is read against (TASK-044), loaded once for the detail and kept in step
 * with what is allowed from it — which is what makes a refusal already allowed read as allowed
 * the next time the task is opened, instead of offering its rule again.
 *
 * A list that cannot be read is an empty one: every refusal then reads as still open, which is
 * the cautious way to be wrong.
 */
export function useWorkspaceRules(workspaceId: string): WorkspaceRules {
  const [allowed, setAllowed] = useState("");
  const [kept, setKept] = useState("");

  useEffect(() => {
    let current = true;
    if (workspaceId === "") return;
    void Promise.all([
      getWorkspacePrompt(workspaceId, AGENT_ALLOWED_KIND).catch(() => ""),
      getWorkspacePrompt(workspaceId, PROTECTED_COMMANDS_KIND).catch(() => ""),
    ]).then(([allowedText, keptText]) => {
      if (!current) return;
      // Text, or nothing: whatever else the bridge answered is a list that could not be read.
      setAllowed(typeof allowedText === "string" ? allowedText : "");
      setKept(typeof keptText === "string" ? keptText : "");
    });
    return () => {
      current = false;
    };
  }, [workspaceId]);

  const allow = useCallback(
    async (lines: readonly string[]) => {
      // Read again rather than trusted from when the detail opened: Settings may have changed it.
      const stored = await getWorkspacePrompt(workspaceId, AGENT_ALLOWED_KIND);
      const next = withAllowedLines(stored, lines);
      if (next === null) return false;
      if (next !== stored) await setWorkspacePrompt(workspaceId, AGENT_ALLOWED_KIND, next);
      setAllowed(next);
      return true;
    },
    [workspaceId],
  );

  const rules = useMemo(() => parseAllowed(allowed).rules, [allowed]);
  const patterns = useMemo(() => protectedPatterns(kept), [kept]);
  return useMemo(() => ({ rules, patterns, allow }), [rules, patterns, allow]);
}
