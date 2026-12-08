import { Bot, Cpu, Gem, HardDrive, Sparkles, SquareTerminal, type LucideIcon } from "lucide-react";
import type { TranslationKey } from "./i18n/translations";
import type { PlatformCommand } from "./requirements";

export interface AiProviderOption {
  id: string;
  label?: string;
  labelKey?: TranslationKey;
  icon: LucideIcon;
  /** Claude Code and Gemini invoke a real CLI subprocess; the rest are shown disabled with a
   * "coming soon" badge so the picker reads as real infrastructure, not a placeholder. */
  available: boolean;
  /** Default binary name shown in Settings when the user hasn't set a path — mirrors each
   * engine's `default_binary()` in the sidecar. For Ollama this is the HTTP endpoint. */
  defaultBinary?: string;
  /** Whether this provider can run an agentic tool loop (edit/write files, MCP). A local
   * completion model (Ollama) can't, so the "fix with AI" buttons, tool settings and MCP notes
   * key off this. Absent → treated as `true` (every CLI engine is agentic). */
  agentic?: boolean;
  /** Authenticates with an API key (stored in the OS keyring) rather than a CLI login, so Settings
   * shows a key field for it. */
  needsApiKey?: boolean;
  /** The CLI accepts a tool allow-list (Claude Code's `--allowedTools`), so configuring one
   * actually changes what it may do. The other agentic CLIs have no such flag — their access is
   * governed by a permission/sandbox mode the app sets per operation — so offering the field there
   * would be a control that does nothing. */
  usesToolAllowlist?: boolean;
  /** True when `defaultBinary` is an HTTP endpoint rather than an executable — Settings then labels
   * the field accordingly and drops the "browse for a file" button. */
  isEndpoint?: boolean;
  /** Where to go to get this provider working. Shown in its Settings row, and surfaced up front
   * when the provider isn't detected — so "Not found" always comes with a way out. */
  setup?: {
    /** Official install / setup page. */
    url: string;
    /** The vendor's recommended one-line install, per platform, when there is one. */
    command?: PlatformCommand;
    /** Command to run once installed, e.g. signing in. */
    postCommand?: string;
  };
}

// Every entry here is selectable. `available: false` is still honoured by the UI (it renders a
// "coming soon" badge) for when a future engine is stubbed in, but nothing is stubbed today.
export const AI_PROVIDERS: AiProviderOption[] = [
  {
    id: "claude",
    label: "Claude Code",
    icon: Bot,
    available: true,
    defaultBinary: "claude",
    usesToolAllowlist: true,
    // The native installer, which Anthropic recommends and which keeps itself updated; npm still
    // works but needs Node 22+, and Homebrew/winget installs do not update on their own.
    setup: {
      url: "https://code.claude.com/docs/en/setup",
      command: { macos: "curl -fsSL https://claude.ai/install.sh | bash", windows: "irm https://claude.ai/install.ps1 | iex" },
    },
  },
  // Gemini now runs through Google's Antigravity CLI (`agy`), the successor to the retired
  // `gemini` CLI, against a Google-account login. Headless via `agy -p`. See the gemini engine adapter.
  {
    id: "gemini",
    label: "Gemini",
    icon: Gem,
    available: true,
    defaultBinary: "agy",
    // A compiled binary from Google's own installer; the first `agy` run signs in through the browser.
    setup: {
      url: "https://antigravity.google/docs/cli/overview",
      command: { macos: "curl -fsSL https://antigravity.google/cli/install.sh | bash", windows: "irm https://antigravity.google/cli/install.ps1 | iex" },
    },
  },
  // OpenAI's CLI, logged in with a **ChatGPT subscription** (`codex login`) rather than metered
  // API credits — that's what separates it from the `openai` entry below. Headless via
  // `codex exec`. See the codex engine adapter.
  {
    id: "codex",
    label: "Codex",
    icon: Cpu,
    available: true,
    defaultBinary: "codex",
    // OpenAI's own installer scripts (the README's), one per platform — `winget` was offered on macOS.
    setup: {
      url: "https://developers.openai.com/codex/cli",
      command: {
        macos: "curl -fsSL https://chatgpt.com/codex/install.sh | sh",
        windows: 'powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 | iex"',
      },
      postCommand: "codex login",
    },
  },
  // opencode is provider-agnostic: it drives whatever model providers the user configured inside
  // it, addressed as `provider/model`. Its own first-party services are addressed explicitly —
  // `opencode/…` for Zen (pay-as-you-go) and `opencode-go/…` for Go (subscription) — so both can
  // be used side by side by pointing different tasks at different prefixes. Headless via
  // `opencode run`. See the opencode engine adapter.
  {
    id: "opencode",
    label: "Open Code",
    icon: SquareTerminal,
    available: true,
    defaultBinary: "opencode",
    // Native Windows is served by npm (its docs also offer Chocolatey and Scoop, and prefer WSL).
    setup: {
      url: "https://opencode.ai/docs/",
      command: { macos: "curl -fsSL https://opencode.ai/install | bash", windows: "npm i -g opencode-ai" },
    },
  },
  // Local models via Ollama (HTTP, not a CLI). Non-agentic: no tool use / MCP, so those features
  // are hidden when it's active. `defaultBinary` is the endpoint. See the ollama engine adapter.
  {
    id: "ollama",
    label: "Ollama",
    icon: HardDrive,
    available: true,
    defaultBinary: "http://localhost:11434",
    agentic: false,
    isEndpoint: true,
    setup: {
      url: "https://ollama.com/download",
      command: { macos: "curl -fsSL https://ollama.com/install.sh | sh", windows: "irm https://ollama.com/install.ps1 | iex" },
      postCommand: "ollama pull qwen2.5-coder",
    },
  },
  // Any endpoint speaking OpenAI's `/v1/chat/completions` — OpenAI itself by default, but the URL
  // is editable, so Azure OpenAI / OpenRouter / Groq / DeepSeek / vLLM all work here. Authenticated
  // with an API key from the OS keyring; non-agentic (no tool loop). See the openai engine adapter.
  {
    id: "openai",
    label: "OpenAI",
    icon: Sparkles,
    available: true,
    defaultBinary: "https://api.openai.com/v1",
    agentic: false,
    needsApiKey: true,
    isEndpoint: true,
    setup: { url: "https://platform.openai.com/api-keys" },
  },
];

export const DEFAULT_AI_PROVIDER = "claude";

/** Whether a provider can run agentic write/tool flows. Unknown or unset → `true` (the CLI
 * engines all are); only a provider explicitly marked `agentic: false` (Ollama) gates off. */
export function isAgenticProvider(providerId: string): boolean {
  return AI_PROVIDERS.find((p) => p.id === providerId)?.agentic !== false;
}

export interface AiModelOption {
  /** Exactly what gets passed to the CLI's `--model`. */
  id: string;
  label?: string;
  labelKey?: TranslationKey;
}

/** Which models each provider offers, keyed by provider id — the settings dropdown and the
 * chat's "what am I talking to" chip both read from here, so wiring up Codex/Gemini later is
 * one more entry rather than a second list to keep in sync. Providers that aren't invokable
 * yet have no entry; `modelDisplayLabel` degrades to showing the raw id for them. */
export const PROVIDER_MODELS: Record<string, AiModelOption[]> = {
  // Claude Code has no "list models" command, so unlike the other providers this list can't be
  // populated live — it's maintained by hand. The "Custom" field is the escape hatch for anything
  // newer than the last release.
  //
  // The previous generation stays listed after the current one: a stored id that is not on this
  // list reads as "Custom", and someone who picked Opus 5 should still see Opus 5. It also keeps
  // `sameModelFamily` honest — with `claude-opus-5` alone, a run reporting `claude-opus-5-5` would
  // be labelled Opus 5.
  claude: [
    { id: "claude-opus-5-5", label: "Opus 5.5" },
    { id: "claude-sonnet-5-5", label: "Sonnet 5.5" },
    { id: "claude-haiku-5-5", label: "Haiku 5.5" },
    { id: "claude-fable-5-2", label: "Fable 5.2" },
    { id: "claude-opus-5", label: "Opus 5" },
    { id: "claude-sonnet-5", label: "Sonnet 5" },
    { id: "claude-opus-4-8", label: "Opus 4.8" },
    { id: "claude-haiku-4-5-20251001", label: "Haiku 4.5" },
    { id: "claude-fable-5", label: "Fable 5" },
  ],
  // Fallback only — shown when `agy models` can't be queried (agy not installed / not signed in).
  // When it can, the Settings picker is populated live from the CLI, so these need not stay current.
  // These are families, which agy takes though `agy models` lists none (measured, 1.5.25): a
  // family runs at the effort chosen beside it, where a listed id (`gemini-4-hydrogen-low`)
  // carries its own and is handed no other.
  gemini: [
    { id: "gemini-4-hydrogen", label: "Gemini 4 Hydrogen" },
    { id: "gemini-4-carbon", label: "Gemini 4 Carbon" },
  ],
  // Fallback only — the real list is read from the catalog Codex caches at
  // `~/.codex/models_cache.json`, which the CLI keeps current on its own. These are only shown
  // before Codex has ever run (no cache file yet).
  codex: [
    { id: "gpt-5.6-sol", label: "GPT-5.6 Sol" },
    { id: "gpt-5.6-terra", label: "GPT-5.6 Terra" },
    { id: "gpt-5.5", label: "GPT-5.5" },
  ],
  // opencode addresses models as `provider/model`, and which are available depends entirely on the
  // providers configured inside it — so these are just format examples, including one of each of
  // its own services (Zen pay-as-you-go vs Go subscription). The live list from `opencode models`
  // is what's normally shown; "Custom" covers the rest.
  opencode: [
    { id: "anthropic/claude-sonnet-4-5", label: "Claude Sonnet 4.5" },
    { id: "openai/gpt-5", label: "GPT-5" },
    { id: "opencode-go/kimi-k3", label: "Kimi K3 (opencode Go)" },
  ],
  // Fallback only — the real list is fetched live from the local server's `/api/tags`. These are
  // common coding models the user may have pulled; shown when Ollama isn't reachable.
  // Fallback only — the real list comes live from `GET /v1/models` once a key is set, and depends
  // entirely on which endpoint the provider points at.
  openai: [
    { id: "gpt-5", label: "GPT-5" },
    { id: "gpt-5-mini", label: "GPT-5 mini" },
    { id: "o3", label: "o3" },
  ],
  ollama: [
    { id: "qwen2.5-coder", label: "Qwen2.5 Coder" },
    { id: "llama3.1", label: "Llama 3.1" },
    { id: "deepseek-coder-v2", label: "DeepSeek Coder V2" },
  ],
};

/**
 * The model a provider drafts commit messages on when the commit row names none — the renderer's
 * copy of each engine's `CommitMessageModel()` (`backend/ai/engine.go`). Only Claude names one; the
 * others use their base model, because the right cheap model depends on what is installed or which
 * endpoint is configured. `TestCommitModelMatchesRenderer` fails if the two copies drift.
 */
export const COMMIT_MESSAGE_MODELS: Readonly<Partial<Record<string, string>>> = {
  claude: "claude-haiku-5-5",
};

/** The pieces of one task's model resolution, as the settings store reads them. */
export interface TaskModelInputs {
  task: string;
  provider: string;
  /** `{provider}_{task}_model`, or null when unset. */
  override: string | null;
  /** `{provider}_model`, or null when unset. */
  base: string | null;
}

/**
 * The model a task runs on — XLANG-005's cascade, in the backend's order (`routing.go`): the task's
 * own model, then for `commit` only the engine's fast model, then the provider's base model. Empty
 * means no `--model` is passed and the CLI picks. Blank counts as unset at every step.
 */
export function resolveTaskModel({ task, provider, override, base }: TaskModelInputs): string {
  const fast = task === "commit" ? (COMMIT_MESSAGE_MODELS[provider] ?? "") : "";
  return modelIdOf(override) || fast || modelIdOf(base);
}

/**
 * A stored model as the id an engine takes: trimmed, and cut at a tab.
 *
 * `agy models` prints `id<TAB>label` since agy 1.5, and before 3.43 the whole line was listed,
 * offered and stored — `gemini-4-neon-high\tGemini 4 Neon (High)` — which agy then refused on
 * every run. Such a value is read as its id wherever a stored model is read, here and in Go
 * (`ai.ModelID`), so an install that has one works without re-picking anything.
 */
export function modelIdOf(stored: string | null | undefined): string {
  const [id = ""] = (stored ?? "").split("\t");
  return id.trim();
}

/** Display name for a provider id — its own label, its translated one, or the raw id for a
 * provider this build doesn't know (which is what a stored id from a newer version looks like). */
export function providerDisplayLabel(providerId: string, t: (key: TranslationKey) => string): string {
  const provider = AI_PROVIDERS.find((p) => p.id === providerId);
  if (!provider) return providerId;
  return provider.label ?? (provider.labelKey ? t(provider.labelKey) : providerId);
}

/** Short, human-readable name for the model a provider is currently pointed at.
 *
 * `modelId` is the raw stored setting, which has three shapes: empty means no `--model` flag
 * is passed at all and the CLI picks for itself (so the honest answer is "whatever it
 * defaults to", not a specific version), a known id maps to its short label, and anything
 * else is a custom id the user typed, shown verbatim. */
export function modelDisplayLabel(
  providerId: string,
  modelId: string,
  t: (key: TranslationKey) => string,
): string {
  const trimmed = modelId.trim();
  if (!trimmed) return t("ai.modelDefault");
  const models = PROVIDER_MODELS[providerId] ?? [];
  const known = models.find((m) => m.id === trimmed) ?? models.find((m) => sameModelFamily(m.id, trimmed));
  if (!known) return trimmed;
  return known.label ?? (known.labelKey ? t(known.labelKey) : trimmed);
}

/** Whether two model ids name the same model at different levels of precision, e.g. the
 * catalog's `claude-opus-4-8` and the dated `claude-opus-4-8-20260101` a run actually reports.
 * The separator is required so `claude-opus-4-8` can't swallow a hypothetical
 * `claude-opus-4-80`. */
function sameModelFamily(a: string, b: string): boolean {
  const [longer, shorter] = a.length >= b.length ? [a, b] : [b, a];
  return longer.startsWith(`${shorter}-`);
}
