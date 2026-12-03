import { useState } from "react";
import { Plus, SlidersHorizontal, Trash2 } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { IconButton } from "../common/IconButton";
import { BUILTIN_PRESETS, presetIdFor, type AgentPreset } from "../../lib/agents/presets";
import { useAgentsStore } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

/** The user's own presets: a name, the line to type, and whether it gets a worktree (AGT-010). */
export function PresetsDialog({ onClose }: { onClose: () => void }) {
  const t = useT();
  const saved = useAgentsStore((s) => s.userPresets);
  const notify = useAgentsStore((s) => s.notify);
  const [presets, setPresets] = useState<AgentPreset[]>(saved);
  const [label, setLabel] = useState("");
  const [command, setCommand] = useState("");
  const [resume, setResume] = useState("");
  const [worktree, setWorktree] = useState(true);
  const [saving, setSaving] = useState(false);

  const add = () => {
    const taken = new Set([...BUILTIN_PRESETS, ...presets].map((p) => p.id));
    const preset: AgentPreset = { id: presetIdFor(label, taken), label: label.trim(), command: command.trim(), worktree, builtin: false };
    if (resume.trim()) preset.resumeCommand = resume.trim();
    setPresets([...presets, preset]);
    setLabel("");
    setCommand("");
    setResume("");
  };

  const save = async () => {
    setSaving(true);
    try {
      await useAgentsStore.getState().savePresets(presets);
      onClose();
    } catch (e) {
      pushErrorToast(String(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title="agents.presetsTitle"
      icon={SlidersHorizontal}
      scroll
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t("common.cancel")}</Button>
          <Button variant="primary" pending={saving} onClick={() => void save()}>
            {t("common.save")}
          </Button>
        </>
      }
    >
      <div className="flex flex-col gap-4 text-ui">
        <label className="flex items-center gap-2">
          <Checkbox
            checked={notify}
            onChange={(on) => void useAgentsStore.getState().setNotify(on).catch((e: unknown) => pushErrorToast(String(e)))}
          />
          {t("agents.notifySetting")}
        </label>
        <ul className="flex flex-col gap-1">
          {BUILTIN_PRESETS.map((p) => (
            <li key={p.id} className="flex items-center gap-2 text-[var(--cf-text-muted)]">
              <span className="w-32 truncate text-[var(--cf-text)]">{p.label}</span>
              <code className="truncate">{p.command || "—"}</code>
            </li>
          ))}
          {presets.map((p) => (
            <li key={p.id} className="flex items-center gap-2">
              <span className="w-32 truncate">{p.label}</span>
              <code className="min-w-0 flex-1 truncate">{p.command || "—"}</code>
              <IconButton
                label="agents.deletePreset"
                icon={Trash2}
                onClick={() => setPresets(presets.filter((other) => other.id !== p.id))}
              />
            </li>
          ))}
        </ul>
        <fieldset className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3">
          <legend className="px-1 text-[var(--cf-text-muted)]">{t("agents.addPreset")}</legend>
          <input value={label} onChange={(e) => setLabel(e.target.value)} placeholder={t("agents.presetLabel")} aria-label={t("agents.presetLabel")} className={FIELD} maxLength={40} />
          <input value={command} onChange={(e) => setCommand(e.target.value)} placeholder={t("agents.presetCommand")} aria-label={t("agents.presetCommand")} className={`${FIELD} font-mono`} />
          <input value={resume} onChange={(e) => setResume(e.target.value)} placeholder={t("agents.presetResume")} aria-label={t("agents.presetResume")} className={`${FIELD} font-mono`} />
          <label className="flex items-center gap-2">
            <Checkbox checked={worktree} onChange={setWorktree} />
            {t("agents.useWorktree")}
          </label>
          <div>
            <Button icon={Plus} disabled={label.trim() === ""} onClick={add}>
              {t("agents.addPreset")}
            </Button>
          </div>
        </fieldset>
      </div>
    </Modal>
  );
}
