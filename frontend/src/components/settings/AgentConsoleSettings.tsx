import { useState } from "react";
import { AgentPermissionsSetting } from "./AgentPermissionsSetting";
import { AgentTransportSetting } from "./AgentTransportSetting";
import { ContextFoldersSettings } from "./ContextFoldersSettings";
import { PipelineAutoResumeSetting } from "./PipelineAutoResumeSetting";
import { UsageHeadlineSetting } from "./UsageHeadlineSetting";
import { WorkspaceConfigTransfer } from "./WorkspaceConfigTransfer";
import { WorkspacePromptEditor } from "./WorkspacePromptEditor";
import { Checkbox } from "../common/Checkbox";
import { AGENT_ALLOWED_KIND, linesLeftOut } from "../../lib/agents/allowed";
import { useAgentsStore } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";

/**
 * The agent consoles' settings: whether one that needs the user raises a system notification
 * (AGT-012, an app-wide setting that used to hide in the presets dialog), and what every console of
 * the workspace is started with (AGT-019) — standing instructions, handed to Claude as an appended
 * system prompt and to Codex as developer instructions, alongside the enabled skills and MCP servers.
 * Then what bounds what an agent runs on its own: how a background turn is held (TASK-044), the
 * commands kept to the person (AGT-030) and what a background turn may do without asking (TASK-040).
 */
export function AgentConsoleSettings() {
  const t = useT();
  const notify = useAgentsStore((s) => s.notify);
  // An import (WS-014) replaces what the editors below read once and hold: counting them is what
  // makes each read again, instead of showing — and saving back — what was there before. The
  // import's own report sits outside what is remounted, or it would go with it.
  const [imports, setImports] = useState(0);
  return (
    <section>
      <h3 className="mb-3 text-title font-semibold">{t("settings.agentConsoles")}</h3>
      <div key={imports}>
      <label className="mb-4 flex items-center gap-2 text-body">
        <Checkbox
          checked={notify}
          onChange={(on) =>
            // The store keeps the old value when the write fails; the toast says why.
            void useAgentsStore.getState().setNotify(on).catch((e: unknown) => pushErrorToast(String(e)))
          }
        />
        {t("agents.notifySetting")}
      </label>
      <AgentTransportSetting />
      <PipelineAutoResumeSetting />
      <UsageHeadlineSetting />
      <h4 className="mb-1 text-body font-semibold">{t("settings.agentInstructions")}</h4>
      <WorkspacePromptEditor
        kind="agent_instructions"
        hintKey="settings.agentInstructionsHint"
        placeholderKey="settings.agentInstructionsPlaceholder"
        resetConfirmKey="settings.agentInstructionsResetConfirm"
        rows={14}
      />
      <h4 className="mt-6 mb-2 text-body font-semibold">{t("settings.agentPermissionsHeading")}</h4>
      <AgentPermissionsSetting />
      <h4 className="mt-6 mb-1 text-body font-semibold">{t("settings.protectedCommands")}</h4>
      <WorkspacePromptEditor
        kind="protected_commands"
        hintKey="settings.protectedCommandsHint"
        placeholderKey="settings.protectedCommandsPlaceholder"
        resetConfirmKey="settings.protectedCommandsResetConfirm"
        rows={6}
      />
      <h4 className="mt-6 mb-1 text-body font-semibold">{t("settings.agentAllowed")}</h4>
      <WorkspacePromptEditor
        kind={AGENT_ALLOWED_KIND}
        hintKey="settings.agentAllowedHint"
        placeholderKey="settings.agentAllowedPlaceholder"
        resetConfirmKey="settings.agentAllowedResetConfirm"
        rows={6}
        leftOut={linesLeftOut}
      />
      <ContextFoldersSettings />
      </div>
      <WorkspaceConfigTransfer onImported={() => setImports((n) => n + 1)} />
    </section>
  );
}
