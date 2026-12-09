import { create } from "zustand";
import { agentCliStatus, agentCliUpdate, getSetting, setSetting } from "../lib/ipc/commands";
import type { AgentCliStatus } from "../types/domain";
import { useAgentsStore } from "./agentsStore";
import { useToastStore } from "./toastStore";
import { translate } from "./languageStore";

/** What a check does with an outdated CLI (CLI-005). */
export type AgentCliMode = "auto" | "notify" | "off";

export const AGENT_CLI_SETTING = "agent_cli_updates";
/** How often the open app looks again. Every launch looks once, ten seconds in. */
export const AGENT_CLI_INTERVAL_MS = 6 * 60 * 60 * 1000;

const parseMode = (raw: string | null): AgentCliMode => (raw === "notify" || raw === "off" ? raw : "auto");

interface AgentCliState {
  mode: AgentCliMode;
  statuses: AgentCliStatus[];
  checking: boolean;
  /** The CLI being updated right now, or null. */
  updating: string | null;
  /** The version each CLI ran at the last check: a change since is an update, whoever made it. */
  known: Record<string, string>;
  lastCheckedAt: number | null;
  init: () => Promise<void>;
  setMode: (mode: AgentCliMode) => Promise<void>;
  /**
   * Reads every CLI, updates the outdated ones when the mode says so, and tells the agents view
   * which CLIs changed version so its open consoles move onto them (AGT-042). `manual` is a click:
   * it updates nothing on its own in any mode, and says when it could not look.
   */
  check: (manual?: boolean) => Promise<void>;
  /** Updates one CLI now (a click, or `check` in `auto`). */
  update: (id: string) => Promise<void>;
  updateAll: () => Promise<void>;
}

const t = translate;
const toast = (message: string, type: "info" | "success" | "error") => useToastStore.getState().pushToast(message, type);

export const useAgentCliStore = create<AgentCliState>((set, get) => {
  /** Takes a fresh reading and reports which CLIs changed version since the last one. */
  const read = async (): Promise<AgentCliStatus[]> => {
    const statuses = await agentCliStatus();
    const known = { ...get().known };
    const changed: AgentCliStatus[] = [];
    for (const cli of statuses) {
      if (!cli.installed || !cli.version) continue;
      const before = known[cli.id];
      if (before !== undefined && before !== cli.version) changed.push(cli);
      known[cli.id] = cli.version;
    }
    set({ statuses, known, lastCheckedAt: Date.now() });
    for (const cli of changed) void useAgentsStore.getState().cliUpdated(cli.id, cli.version);
    return statuses;
  };

  return {
    mode: "auto",
    statuses: [],
    checking: false,
    updating: null,
    known: {},
    lastCheckedAt: null,

    init: async () => {
      set({ mode: parseMode(await getSetting(AGENT_CLI_SETTING).catch(() => null)) });
    },

    setMode: async (mode) => {
      set({ mode });
      await setSetting(AGENT_CLI_SETTING, mode);
    },

    check: async (manual = false) => {
      if (get().checking || get().updating) return;
      if (!manual && get().mode === "off") return;
      set({ checking: true });
      try {
        const statuses = await read();
        if (manual) return;
        const outdated = statuses.filter((cli) => cli.outdated && cli.can_update);
        if (get().mode === "auto") {
          for (const cli of outdated) await get().update(cli.id);
        } else {
          for (const cli of outdated) {
            toast(t("agentCli.available", { name: cli.name, from: cli.version, to: cli.latest ?? "" }), "info");
          }
        }
      } catch (e) {
        // A check nobody asked for stays quiet when it cannot look, as the app's own updater does.
        if (manual) toast(String(e), "error");
      } finally {
        set({ checking: false });
      }
    },

    update: async (id) => {
      if (get().updating) return;
      const name = get().statuses.find((cli) => cli.id === id)?.name ?? id;
      set({ updating: id });
      try {
        const result = await agentCliUpdate(id);
        if (!result.ok) {
          toast(t("agentCli.failed", { name, message: result.message ?? "" }), "error");
        } else if (result.after && result.after !== result.before) {
          toast(t("agentCli.updated", { name, from: result.before, to: result.after }), "success");
        }
      } catch (e) {
        toast(t("agentCli.failed", { name, message: String(e) }), "error");
      } finally {
        set({ updating: null });
      }
      // Read again: the new version is what `read` passes on to the open consoles.
      await read().catch(() => undefined);
    },

    updateAll: async () => {
      for (const cli of get().statuses.filter((c) => c.outdated && c.can_update)) await get().update(cli.id);
    },
  };
});
