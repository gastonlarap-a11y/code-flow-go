/**
 * What a new console in the agents view runs (22-agent-terminals.md, AGT-010).
 *
 * The built-in presets are the CLIs CodeFlow already drives as AI engines (`aiProviders.ts`), plus
 * a plain shell. A preset's command is typed into the shell as its first line (AGT-006), so it
 * resolves through the user's own PATH exactly as it would in their terminal — an agent that is not
 * installed prints the shell's "command not found" in its pane, which is the honest answer.
 */
export interface AgentPreset {
  id: string;
  label: string;
  /** The line typed into the shell; "" for a plain shell. */
  command: string;
  /** What to type to pick up where a stopped session left off; falls back to `command`. */
  resumeCommand?: string;
  /** Whether a new session of this preset gets its own worktree by default. */
  worktree: boolean;
  /** Built-in presets cannot be edited or deleted, only hidden behind the user's own. */
  builtin: boolean;
}

export const SHELL_PRESET_ID = "shell";

export const BUILTIN_PRESETS: readonly AgentPreset[] = [
  { id: "claude", label: "Claude Code", command: "claude", resumeCommand: "claude --continue", worktree: true, builtin: true },
  { id: "codex", label: "Codex", command: "codex", resumeCommand: "codex resume --last", worktree: true, builtin: true },
  { id: "opencode", label: "opencode", command: "opencode", resumeCommand: "opencode --continue", worktree: true, builtin: true },
  // Google's Antigravity CLI, which replaced the `gemini` CLI (see `aiProviders.ts`).
  { id: "gemini", label: "Antigravity", command: "agy", resumeCommand: "agy --continue", worktree: true, builtin: true },
  { id: SHELL_PRESET_ID, label: "Shell", command: "", worktree: false, builtin: true },
];

/** The settings key the user's own presets are stored under, as JSON. */
export const PRESETS_SETTING = "agent_presets";

const MAX_LABEL = 40;
const MAX_COMMAND = 2000;

/**
 * Reads the user's presets from their stored JSON, dropping anything malformed rather than failing:
 * a hand-edited or older setting must never cost the user the view.
 */
export function parseUserPresets(raw: string | null | undefined): AgentPreset[] {
  if (!raw) return [];
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return [];
  }
  if (!Array.isArray(parsed)) return [];

  const seen = new Set(BUILTIN_PRESETS.map((p) => p.id));
  const out: AgentPreset[] = [];
  for (const entry of parsed) {
    const preset = toPreset(entry);
    if (!preset || seen.has(preset.id)) continue;
    seen.add(preset.id);
    out.push(preset);
  }
  return out;
}

function toPreset(entry: unknown): AgentPreset | null {
  if (typeof entry !== "object" || entry === null) return null;
  const record = entry as Record<string, unknown>; // narrowed field by field below
  const { id, label, command, resumeCommand, worktree } = record;
  if (typeof id !== "string" || !/^[a-z0-9-]{1,40}$/.test(id)) return null;
  if (typeof label !== "string" || label.trim() === "" || label.length > MAX_LABEL) return null;
  if (typeof command !== "string" || command.length > MAX_COMMAND || /[\r\n]/.test(command)) return null;
  const preset: AgentPreset = { id, label: label.trim(), command: command.trim(), worktree: worktree === true, builtin: false };
  if (typeof resumeCommand === "string" && resumeCommand.trim() !== "" && !/[\r\n]/.test(resumeCommand)) {
    preset.resumeCommand = resumeCommand.trim();
  }
  return preset;
}

/** The user's presets as they are stored. */
export function serializeUserPresets(presets: readonly AgentPreset[]): string {
  return JSON.stringify(
    presets
      .filter((p) => !p.builtin)
      .map(({ id, label, command, resumeCommand, worktree }) => ({ id, label, command, resumeCommand, worktree })),
  );
}

/** A preset id derived from its label, unique among `taken`. */
export function presetIdFor(label: string, taken: ReadonlySet<string>): string {
  const base =
    label
      .toLowerCase()
      .normalize("NFD")
      .replace(/[̀-ͯ]/g, "")
      .replace(/[^a-z0-9]+/g, "-")
      .replace(/^-+|-+$/g, "")
      .slice(0, 32) || "preset";
  let id = base;
  for (let n = 2; taken.has(id); n++) id = `${base}-${n}`;
  return id;
}

/** Why a user preset cannot be saved as typed, or null when it can. */
export type PresetProblem = "noLabel" | "duplicateLabel" | "noCommand";

/**
 * Checks a user preset against the others. A label must be unique — case and accents aside —
 * because the launch dialog lists presets by it. A command is required: the empty command is the
 * built-in shell's. Whether the CLI exists is not checked: the app's PATH is not the console shell's.
 */
export function presetProblem(
  draft: { label: string; command: string },
  others: readonly AgentPreset[],
): PresetProblem | null {
  const label = draft.label.trim();
  if (!label) return "noLabel";
  if (!draft.command.trim()) return "noCommand";
  const fold = (s: string) => s.trim().toLowerCase().normalize("NFD").replace(/[̀-ͯ]/g, "");
  if (others.some((p) => fold(p.label) === fold(label))) return "duplicateLabel";
  return null;
}

/** The command a session types when it is started again after the app was closed. */
export function resumeCommandOf(preset: AgentPreset | undefined, fallback: string): string {
  return preset?.resumeCommand ?? preset?.command ?? fallback;
}
