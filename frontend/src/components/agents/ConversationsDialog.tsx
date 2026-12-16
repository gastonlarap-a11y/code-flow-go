import { useEffect, useState } from "react";
import { History, Play, SquarePlus } from "lucide-react";
import type { AgentConversation } from "../../types/domain";
import { listAgentConversations } from "../../lib/ipc/commands";
import { allPresets, useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";
import { Modal } from "../common/Modal";
import { TextField } from "../common/TextField";
import { Button } from "../common/Button";
import { EmptyState } from "../common/EmptyState";

/**
 * A Claude console's past conversations in its folder (AGT-051): found by title or first prompt,
 * and gone back to — in this console, or in a new one beside it.
 */
export function ConversationsDialog({ session, onClose }: { session: AgentSession; onClose: () => void }) {
  const t = useT();
  const [list, setList] = useState<{ cwd: string; items: AgentConversation[] } | null>(null);
  const [query, setQuery] = useState("");
  const [pending, setPending] = useState(false);

  useEffect(() => {
    let alive = true;
    listAgentConversations(session.cwd)
      .then((items) => alive && setList({ cwd: session.cwd, items }))
      .catch((error: unknown) => {
        if (!alive) return;
        pushErrorToast(String(error));
        setList({ cwd: session.cwd, items: [] });
      });
    return () => {
      alive = false;
    };
  }, [session.cwd]);

  const items = list?.cwd === session.cwd ? list.items : null;
  const q = query.trim().toLowerCase();
  const shown = items?.filter((c) => !q || c.title.toLowerCase().includes(q) || c.first_prompt.toLowerCase().includes(q)) ?? [];

  const run = async (action: () => Promise<unknown>) => {
    setPending(true);
    try {
      await action();
      onClose();
    } catch (error) {
      pushErrorToast(String(error));
    } finally {
      setPending(false);
    }
  };

  const here = (id: string) => run(() => useAgentsStore.getState().resumeIn(session.key, id));
  const beside = (id: string) =>
    run(() => {
      const store = useAgentsStore.getState();
      const preset = allPresets(store.userPresets).find((p) => p.id === session.presetId);
      if (!preset) throw new Error(t("agents.conversationsNoPreset"));
      return store.launch({
        preset,
        cwd: session.cwd,
        projectId: session.projectId,
        repoContext: session.repoContext,
        workspaceId: session.workspaceId,
        agentId: session.agentId,
        agentName: session.agentName,
        model: session.model,
        effort: session.effort,
        extraFolders: session.extraFolders,
        autonomy: session.autonomy,
        openingCommand: `${session.command} --resume ${id}`,
      });
    });

  return (
    <Modal title="agents.conversations" icon={History} size="lg" scroll onClose={onClose} dismissible={!pending}>
      <div className="flex flex-col gap-2">
        <TextField
          look="dialog"
          autoFocus
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={t("agents.conversationsSearch")}
          aria-label={t("agents.conversationsSearch")}
        />
        {items === null ? (
          <p className="text-ui text-[var(--cf-text-muted)]">{t("agents.loading")}</p>
        ) : shown.length === 0 ? (
          <EmptyState icon={History} title={t(items.length === 0 ? "agents.conversationsNone" : "agents.conversationsNoMatch")} />
        ) : (
          <ul className="flex flex-col divide-y divide-[var(--cf-border)]">
            {shown.map((conversation) => (
              <li key={conversation.id} className="flex items-center gap-2 py-1.5">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-ui font-medium text-[var(--cf-text)]">{conversation.title}</p>
                  {conversation.first_prompt !== conversation.title && (
                    <p className="truncate text-badge text-[var(--cf-text-muted)]">{conversation.first_prompt}</p>
                  )}
                  <p className="text-badge text-[var(--cf-text-muted)]">
                    {t("agents.conversationsMeta", {
                      prompts: conversation.prompts,
                      when: new Date(conversation.updated_at).toLocaleString(),
                    })}
                    {conversation.id === session.agentSession && ` · ${t("agents.conversationsCurrent")}`}
                  </p>
                </div>
                <Button icon={Play} disabled={pending} onClick={() => void here(conversation.id)}>
                  {t("agents.conversationsHere")}
                </Button>
                <Button icon={SquarePlus} disabled={pending} onClick={() => void beside(conversation.id)}>
                  {t("agents.conversationsBeside")}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </Modal>
  );
}
