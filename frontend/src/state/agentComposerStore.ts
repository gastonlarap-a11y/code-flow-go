import { create } from "zustand";
import { getSetting, setSetting } from "../lib/ipc/commands";
import { composerCli, inTurn, promptInput, readyForPrompt, remember, type QueuedPrompt } from "../lib/agents/composer";
import { inWorkspace } from "../lib/agents/workspaceScope";
import { useAgentsStore, type AgentSession } from "./agentsStore";
import { useUiStore } from "./uiStore";
import { useWorkspaceStore } from "./workspaceStore";

/**
 * What the composers under the agent consoles hold (AGT-053): each console's draft and the images
 * pasted into it, the prompts waiting for its agent's turn to end (AGT-056), and — across consoles —
 * the prompts sent before and the ones the person saved (AGT-057).
 */

export const HISTORY_SETTING = "agents_prompt_history";
export const SAVED_PROMPTS_SETTING = "agents_saved_prompts";

export interface SavedPrompt {
  id: string;
  text: string;
}

interface ComposerState {
  drafts: Record<string, string>;
  /** Paths of the images pasted into each console's draft, sent with it. */
  images: Record<string, string[]>;
  /** Prompts waiting for each console's turn to end, oldest first. */
  queues: Record<string, QueuedPrompt[]>;
  history: string[];
  saved: SavedPrompt[];
  /** Asked once by the first composer that shows. */
  load: () => Promise<void>;
  setDraft: (key: string, text: string) => void;
  /** Adds `text` to a console's draft, on a line of its own after what is there. */
  appendToDraft: (key: string, text: string) => void;
  addImage: (key: string, path: string) => void;
  removeImage: (key: string, path: string) => void;
  /**
   * Sends the draft — or queues it when the agent is in a turn — and clears it. Returns what
   * became of it, for the composer to say.
   */
  submit: (key: string) => "sent" | "queued" | "empty";
  /** The same for a text that never was a draft: "Ask to fix", which sends at once (AGT-055). */
  submitText: (key: string, text: string) => "sent" | "queued" | "empty";
  dropQueued: (key: string, index: number) => void;
  /** Sends a queued prompt now, whatever the agent is doing. */
  sendQueuedNow: (key: string, index: number) => void;
  /** A console's state changed: its queue sends its next prompt if the agent is ready for one. */
  drain: (key: string) => void;
  savePrompt: (text: string) => Promise<void>;
  deleteSaved: (id: string) => Promise<void>;
}

let loaded = false;

const sessionOf = (key: string) => useAgentsStore.getState().sessions.find((s) => s.key === key);
const statusOf = (session: AgentSession | undefined) =>
  session?.sessionId ? useAgentsStore.getState().statuses[session.sessionId] : undefined;

function parseList(raw: string | null): unknown[] {
  if (!raw) return [];
  try {
    const parsed: unknown = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    // A setting written by hand or by a broken build: start over rather than refuse to open.
    return [];
  }
}

export const useAgentComposerStore = create<ComposerState>((set, get) => {
  /** Writes a prompt to the console — to every console linked to it too (AGT-014) — and remembers it. */
  const send = (key: string, prompt: QueuedPrompt) => {
    useAgentsStore.getState().write(key, promptInput(prompt.text, prompt.images));
    // A slash command is the bar's or a quick one typed: not a prompt worth bringing back with ↑.
    if (prompt.text.trim() && !prompt.text.trim().startsWith("/")) {
      const history = remember(get().history, prompt.text);
      set({ history });
      // Losing the history costs ↑ in the composer, never the prompt that was just sent.
      setSetting(HISTORY_SETTING, JSON.stringify(history)).catch(() => {});
    }
  };

  const enqueue = (key: string, prompt: QueuedPrompt) =>
    set((s) => ({ queues: { ...s.queues, [key]: [...(s.queues[key] ?? []), prompt] } }));

  const deliver = (key: string, prompt: QueuedPrompt): "sent" | "queued" | "empty" => {
    if (!prompt.text.trim() && prompt.images.length === 0) return "empty";
    const session = sessionOf(key);
    if (!session?.sessionId) return "empty";
    // Behind what is already waiting, or behind the turn under way: prompts reach the agent in order.
    if (inTurn(statusOf(session)) || (get().queues[key]?.length ?? 0) > 0) {
      enqueue(key, prompt);
      return "queued";
    }
    send(key, prompt);
    return "sent";
  };

  const persistSaved = (saved: SavedPrompt[]) => setSetting(SAVED_PROMPTS_SETTING, JSON.stringify(saved));

  return {
    drafts: {},
    images: {},
    queues: {},
    history: [],
    saved: [],

    load: async () => {
      if (loaded) return;
      loaded = true;
      const [rawHistory, rawSaved] = await Promise.all([
        getSetting(HISTORY_SETTING).catch(() => null),
        getSetting(SAVED_PROMPTS_SETTING).catch(() => null),
      ]);
      const history = parseList(rawHistory).filter((h): h is string => typeof h === "string");
      const saved = parseList(rawSaved).flatMap((entry): SavedPrompt[] => {
        if (typeof entry !== "object" || entry === null) return [];
        const { id, text } = entry as Record<string, unknown>; // narrowed field by field below
        return typeof id === "string" && typeof text === "string" && text.trim() ? [{ id, text }] : [];
      });
      set({ history, saved });
    },

    setDraft: (key, text) => set((s) => ({ drafts: { ...s.drafts, [key]: text } })),

    appendToDraft: (key, text) =>
      set((s) => {
        const held = s.drafts[key]?.replace(/\s+$/, "") ?? "";
        return { drafts: { ...s.drafts, [key]: held ? `${held}\n\n${text}` : text } };
      }),

    addImage: (key, path) => set((s) => ({ images: { ...s.images, [key]: [...(s.images[key] ?? []), path] } })),

    removeImage: (key, path) =>
      set((s) => ({ images: { ...s.images, [key]: (s.images[key] ?? []).filter((p) => p !== path) } })),

    submit: (key) => {
      const prompt = { text: get().drafts[key] ?? "", images: [...(get().images[key] ?? [])] };
      const outcome = deliver(key, prompt);
      if (outcome !== "empty") set((s) => ({ drafts: { ...s.drafts, [key]: "" }, images: { ...s.images, [key]: [] } }));
      return outcome;
    },

    submitText: (key, text) => deliver(key, { text, images: [] }),

    dropQueued: (key, index) =>
      set((s) => ({ queues: { ...s.queues, [key]: (s.queues[key] ?? []).filter((_, i) => i !== index) } })),

    sendQueuedNow: (key, index) => {
      const prompt = get().queues[key]?.[index];
      if (!prompt) return;
      get().dropQueued(key, index);
      send(key, prompt);
    },

    drain: (key) => {
      const [next, ...rest] = get().queues[key] ?? [];
      if (!next) return;
      const session = sessionOf(key);
      if (!session?.sessionId) {
        // The console stopped: what was waiting for it has nowhere to go.
        set((s) => ({ queues: { ...s.queues, [key]: [] } }));
        return;
      }
      if (!readyForPrompt(statusOf(session))) return;
      set((s) => ({ queues: { ...s.queues, [key]: rest } }));
      send(key, next);
    },

    savePrompt: async (text) => {
      const trimmed = text.trim();
      if (!trimmed || get().saved.some((p) => p.text === trimmed)) return;
      const saved = [{ id: `prompt-${Date.now().toString(36)}`, text: trimmed }, ...get().saved];
      set({ saved });
      await persistSaved(saved);
    },

    deleteSaved: async (id) => {
      const saved = get().saved.filter((p) => p.id !== id);
      set({ saved });
      await persistSaved(saved);
    },
  };
});

/**
 * Every console's queue follows its agent: when a status arrives the console it belongs to may send
 * its next prompt. Subscribed once, for the app's lifetime — a queue drains while its pane is out of
 * view too.
 */
let following = false;
export function followQueues(): void {
  if (following) return;
  following = true;
  useAgentsStore.subscribe((state, before) => {
    if (state.statuses === before.statuses && state.sessions === before.sessions) return;
    const { queues, drain } = useAgentComposerStore.getState();
    for (const key of Object.keys(queues)) {
      if ((queues[key]?.length ?? 0) > 0) drain(key);
    }
  });
}

/**
 * The agent console something is sent to (AGT-055): the focused one when it is a running agent of
 * the workspace in view, otherwise the last such console opened. Null when there is none.
 */
export function agentTarget(
  sessions: readonly AgentSession[],
  focusedKey: string | null,
  activeWorkspaceId: string | null,
): string | null {
  const running = sessions.filter((s) => s.sessionId && composerCli(s.command) && inWorkspace(s, activeWorkspaceId));
  return running.find((s) => s.key === focusedKey)?.key ?? running.at(-1)?.key ?? null;
}

/**
 * Hands `text` to an agent (AGT-055): into the draft of the console `agentTarget` picks — or sent at
 * once with `submit` — and that console is shown. With none running, the new-console dialog opens on
 * the active project with the text as its task.
 */
export function sendToAgent(text: string, { submit = false }: { submit?: boolean } = {}): "sent" | "queued" | "draft" | "new" {
  const agents = useAgentsStore.getState();
  const key = agentTarget(agents.sessions, agents.focusedKey, useWorkspaceStore.getState().activeWorkspaceId);
  if (!key) {
    const folder = useWorkspaceStore.getState().activeProject()?.local_path ?? "";
    agents.openInFolder(folder, text);
    return "new";
  }
  agents.setMode("consoles");
  agents.focus(key);
  useUiStore.getState().setActiveView("agents");
  const composer = useAgentComposerStore.getState();
  if (submit) {
    const outcome = composer.submitText(key, text);
    return outcome === "empty" ? "draft" : outcome;
  }
  composer.appendToDraft(key, text);
  return "draft";
}
