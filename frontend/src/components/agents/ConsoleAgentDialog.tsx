import { useState } from "react";
import { UserCog } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Select } from "../common/Select";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import { agentLabel, useWorkspaceAgents } from "../../lib/agents/useWorkspaceAgents";

/**
 * Who a console works as, changed after it was launched (AGT-033).
 *
 * An agent's prompt is part of the instructions a console is started with, so changing it means
 * starting the console again; the dialog says so before it does.
 */
export function ConsoleAgentDialog({ session, onClose }: { session: AgentSession; onClose: () => void }) {
  const t = useT();
  const agents = useWorkspaceAgents(session.workspaceId);
  const [agentId, setAgentId] = useState(session.agentId ?? "");
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const changed = agentId !== (session.agentId ?? "");

  const apply = async () => {
    setPending(true);
    setError(null);
    try {
      const agent = agents.find((a) => a.id === agentId);
      await useAgentsStore.getState().setAgent(session.key, agent ? { id: agent.id, name: agent.name } : null);
      onClose();
    } catch (e) {
      setError(String(e));
    } finally {
      setPending(false);
    }
  };

  return (
    <Modal
      title="agents.changeAgent"
      icon={UserCog}
      onClose={onClose}
      dismissible={!pending}
      footer={
        <>
          <Button onClick={onClose} disabled={pending}>
            {t("common.cancel")}
          </Button>
          <Button variant="primary" pending={pending} disabled={!changed} onClick={() => void apply()}>
            {t(session.sessionId ? "agents.changeAgentRestart" : "agents.changeAgentApply")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <label className="flex flex-col gap-1 text-ui text-[var(--cf-text-muted)]">
          {t("tasks.agent")}
          <Select
            value={agentId}
            onChange={setAgentId}
            ariaLabel={t("tasks.agent")}
            options={[
              { value: "", label: t("tasks.agent.none") },
              // The one it has stays choosable even when it has been switched off since.
              ...(session.agentId && !agents.some((a) => a.id === session.agentId)
                ? [{ value: session.agentId, label: session.agentName ?? session.agentId }]
                : []),
              ...agents.map((agent) => ({ value: agent.id, label: agentLabel(agent) })),
            ]}
          />
        </label>
        <p className="text-badge text-[var(--cf-text-muted)]">
          {t(session.sessionId ? "agents.changeAgentHintRunning" : "agents.changeAgentHint")}
        </p>
        {error && (
          <p role="alert" className="text-ui text-[var(--cf-danger)]">
            {error}
          </p>
        )}
      </div>
    </Modal>
  );
}
