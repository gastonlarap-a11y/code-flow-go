import { useEffect, useState } from "react";
import { listWorkspaceAgents } from "../ipc/commands";
import { modelAndEffort } from "./effort";
import type { WorkspaceAgent } from "../../types/domain";

/**
 * The workspace's agents that are switched on, for choosing who a console works as (AGT-033).
 *
 * A failure to read them leaves the list empty, which reads as "no agent of its own": the choice
 * is an extra, and a console is worth launching without it.
 */
export function useWorkspaceAgents(workspaceId: string | null | undefined): WorkspaceAgent[] {
  const [loaded, setLoaded] = useState<{ workspaceId: string; agents: WorkspaceAgent[] } | null>(null);
  useEffect(() => {
    if (!workspaceId) return;
    let current = true;
    listWorkspaceAgents(workspaceId)
      .then((found) => current && setLoaded({ workspaceId, agents: found.filter((agent) => agent.enabled) }))
      .catch(() => current && setLoaded({ workspaceId, agents: [] }));
    return () => {
      current = false;
    };
  }, [workspaceId]);
  // Another workspace's list is never offered while this one's is on its way.
  return loaded && loaded.workspaceId === workspaceId ? loaded.agents : [];
}

/** How an agent reads in a list: its name, and the model and effort it has of its own. */
export function agentLabel(agent: Pick<WorkspaceAgent, "name" | "model" | "effort">): string {
  const own = modelAndEffort(agent.model, agent.effort);
  return own ? `${agent.name} — ${own}` : agent.name;
}
