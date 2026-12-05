/** The `agent_pipeline_auto_resume` setting (TASK-016): whether a pipeline whose engine ran out of
 * quota waits and goes on by itself. Anything but `off` is on, which is how
 * `ai.Router.PipelinesAutoResume` reads it. */
export type AutoResume = "on" | "off";

export const AUTO_RESUME_KEY = "agent_pipeline_auto_resume";

export function parseAutoResume(stored: string | null): AutoResume {
  return stored?.trim().toLowerCase() === "off" ? "off" : "on";
}
