import { contextCliOf } from "./context";

/**
 * How much a console's agent may do without asking (AGT-048), chosen per console. Go types it as
 * the CLI's flags (`withAutonomy`, `backend/terminal/autonomy.go`); this side only decides which
 * levels the launch dialog offers for a command. Absent is the person's own configuration.
 */
export type Autonomy = "ask" | "edits" | "free";

export const AUTONOMY_LEVELS: readonly Autonomy[] = ["ask", "edits", "free"];

export const isAutonomy = (value: unknown): value is Autonomy =>
  typeof value === "string" && (AUTONOMY_LEVELS as readonly string[]).includes(value);

/**
 * The levels a command is offered, in order. Mirrors Go: Claude takes all three; Codex asks or edits
 * — never `free`, since a workspace's protected commands reach it only as words; agy edits, having
 * no mode that asks about every edit.
 */
export function autonomyLevels(command: string): readonly Autonomy[] {
  switch (contextCliOf(command)) {
    case "claude":
      return AUTONOMY_LEVELS;
    case "codex":
      return ["ask", "edits"];
    case "gemini":
      return ["edits"];
    default:
      return [];
  }
}
