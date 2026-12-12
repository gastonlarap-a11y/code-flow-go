import { useEffect, useState } from "react";
import { getSetting, setSetting } from "../../lib/ipc/commands";
import { fixVerifyCommandKey } from "../../lib/reviewStandard";
import { useT } from "../../state/languageStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { TextField } from "../common/TextField";

/**
 * The command a project's AI fixes are checked with (AI-062) — its tests, its type check, whatever
 * says "this still works". Per project and not per workspace: two repositories of one workspace
 * rarely share a test command. Empty means a fix is not checked.
 */
export function FixVerifyCommandSetting() {
  const t = useT();
  const project = useWorkspaceStore((s) => {
    const projects = s.activeWorkspaceId ? (s.projectsByWorkspace[s.activeWorkspaceId] ?? []) : [];
    return projects.find((p) => p.id === s.activeProjectId) ?? null;
  });
  const projectId = project?.id ?? null;
  // What is stored, and for which project it was read: a draft read for one project is never
  // shown, or saved, as another's.
  const [loaded, setLoaded] = useState<{ projectId: string; stored: string } | null>(null);
  const [draft, setDraft] = useState("");

  useEffect(() => {
    if (!projectId) return;
    let cancelled = false;
    void getSetting(fixVerifyCommandKey(projectId))
      .catch(() => null)
      .then((stored) => {
        if (cancelled) return;
        setLoaded({ projectId, stored: stored ?? "" });
        setDraft(stored ?? "");
      });
    return () => {
      cancelled = true;
    };
  }, [projectId]);

  if (!project) return null;
  const ready = loaded?.projectId === project.id;

  const save = async () => {
    if (!ready) return;
    const next = draft.trim();
    if (next === loaded.stored) return;
    await setSetting(fixVerifyCommandKey(project.id), next);
    setLoaded({ projectId: project.id, stored: next });
  };

  return (
    <div className="mb-4 rounded-md border border-[var(--cf-border)] px-3 py-2.5">
      <label className="block">
        {/* The project is named beside the label, not inside it: the label is also what Settings'
            search matches, and a search cannot fill a placeholder. */}
        <span className="text-body font-medium">
          {t("settings.fixVerifyCommand")} <span className="font-mono text-[var(--cf-text-muted)]">· {project.name}</span>
        </span>
        <span className="mt-0.5 block text-relaxed text-[var(--cf-text-muted)]">{t("settings.fixVerifyCommandHint")}</span>
        <TextField
          look="settings"
          value={ready ? draft : ""}
          disabled={!ready}
          onChange={(e) => setDraft(e.target.value)}
          onBlur={() => void save()}
          onKeyDown={(e) => e.key === "Enter" && void save()}
          placeholder="pnpm test"
          autoComplete="off"
          spellCheck={false}
          className="mt-2 w-full font-mono"
        />
      </label>
    </div>
  );
}
