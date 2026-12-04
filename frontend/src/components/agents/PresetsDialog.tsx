import { useState } from "react";
import { Copy, Pencil, Plus, SlidersHorizontal, Trash2 } from "lucide-react";
import { Modal } from "../common/Modal";
import { Button } from "../common/Button";
import { Checkbox } from "../common/Checkbox";
import { IconButton } from "../common/IconButton";
import { BUILTIN_PRESETS, presetIdFor, presetProblem, type AgentPreset } from "../../lib/agents/presets";
import { useAgentsStore } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

const PROBLEM_KEY = {
  noLabel: "agents.presetNoLabel",
  noCommand: "agents.presetNoCommand",
  duplicateLabel: "agents.presetDuplicateLabel",
} as const;

interface Draft {
  /** The user preset being edited, or null for a new one. */
  editingId: string | null;
  label: string;
  command: string;
  resume: string;
  worktree: boolean;
}

const EMPTY: Draft = { editingId: null, label: "", command: "", resume: "", worktree: true };

/**
 * The user's own presets: a name, the line to type, and whether it gets a worktree (AGT-010). Own
 * presets can be edited; a built-in one is copied into the form as the start of a new one.
 */
export function PresetsDialog({ onClose }: { onClose: () => void }) {
  const t = useT();
  const saved = useAgentsStore((s) => s.userPresets);
  const [presets, setPresets] = useState<AgentPreset[]>(saved);
  const [draft, setDraft] = useState<Draft>(EMPTY);
  const [saving, setSaving] = useState(false);

  const others = [...BUILTIN_PRESETS, ...presets].filter((p) => p.id !== draft.editingId);
  const problem = presetProblem(draft, others);
  // Nothing typed yet is not an error worth showing.
  const showProblem = problem !== null && (draft.label.trim() !== "" || draft.command.trim() !== "");

  const edit = (p: AgentPreset) =>
    setDraft({ editingId: p.id, label: p.label, command: p.command, resume: p.resumeCommand ?? "", worktree: p.worktree });

  const duplicate = (p: AgentPreset) =>
    setDraft({
      editingId: null,
      label: t("agents.presetCopyOf", { label: p.label }),
      command: p.command,
      resume: p.resumeCommand ?? "",
      worktree: p.worktree,
    });

  const commit = () => {
    if (problem) return;
    const id = draft.editingId ?? presetIdFor(draft.label, new Set([...BUILTIN_PRESETS, ...presets].map((p) => p.id)));
    const preset: AgentPreset = { id, label: draft.label.trim(), command: draft.command.trim(), worktree: draft.worktree, builtin: false };
    if (draft.resume.trim()) preset.resumeCommand = draft.resume.trim();
    setPresets(draft.editingId ? presets.map((p) => (p.id === id ? preset : p)) : [...presets, preset]);
    setDraft(EMPTY);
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
        <ul className="flex flex-col gap-1">
          {BUILTIN_PRESETS.map((p) => (
            <li key={p.id} className="flex items-center gap-2 text-[var(--cf-text-muted)]">
              <span className="w-32 truncate text-[var(--cf-text)]">{p.label}</span>
              <code className="min-w-0 flex-1 truncate">{p.command || "—"}</code>
              {p.command && <IconButton label="agents.duplicatePreset" icon={Copy} onClick={() => duplicate(p)} />}
            </li>
          ))}
          {presets.map((p) => (
            <li
              key={p.id}
              className={`flex items-center gap-2 rounded ${draft.editingId === p.id ? "bg-overlay-hover" : ""}`}
            >
              <span className="w-32 truncate">{p.label}</span>
              <code className="min-w-0 flex-1 truncate">{p.command || "—"}</code>
              <IconButton label="agents.editPreset" icon={Pencil} onClick={() => edit(p)} />
              <IconButton
                label="agents.deletePreset"
                icon={Trash2}
                onClick={() => {
                  setPresets(presets.filter((other) => other.id !== p.id));
                  if (draft.editingId === p.id) setDraft(EMPTY);
                }}
              />
            </li>
          ))}
        </ul>
        <fieldset className="flex flex-col gap-2 rounded-md border border-[var(--cf-border)] p-3">
          <legend className="px-1 text-[var(--cf-text-muted)]">
            {t(draft.editingId ? "agents.editPreset" : "agents.addPreset")}
          </legend>
          <input
            value={draft.label}
            onChange={(e) => setDraft({ ...draft, label: e.target.value })}
            placeholder={t("agents.presetLabel")}
            aria-label={t("agents.presetLabel")}
            className={FIELD}
            maxLength={40}
          />
          <input
            value={draft.command}
            onChange={(e) => setDraft({ ...draft, command: e.target.value })}
            placeholder={t("agents.presetCommand")}
            aria-label={t("agents.presetCommand")}
            className={`${FIELD} font-mono`}
          />
          <input
            value={draft.resume}
            onChange={(e) => setDraft({ ...draft, resume: e.target.value })}
            placeholder={t("agents.presetResume")}
            aria-label={t("agents.presetResume")}
            className={`${FIELD} font-mono`}
          />
          <label className="flex items-center gap-2">
            <Checkbox checked={draft.worktree} onChange={(worktree) => setDraft({ ...draft, worktree })} />
            {t("agents.useWorktree")}
          </label>
          {showProblem && problem && (
            <p role="alert" className="text-badge text-[var(--cf-danger)]">
              {t(PROBLEM_KEY[problem])}
            </p>
          )}
          <div className="flex gap-2">
            <Button icon={draft.editingId ? Pencil : Plus} disabled={problem !== null} onClick={commit}>
              {t(draft.editingId ? "agents.updatePreset" : "agents.addPreset")}
            </Button>
            {(draft.editingId || draft.label || draft.command) && (
              <Button variant="ghost" onClick={() => setDraft(EMPTY)}>
                {t("common.cancel")}
              </Button>
            )}
          </div>
        </fieldset>
      </div>
    </Modal>
  );
}
