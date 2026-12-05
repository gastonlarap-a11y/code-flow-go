import { useEffect, useState } from "react";
import { Select } from "../common/Select";
import { getSetting, setSetting } from "../../lib/ipc/commands";
import { AUTO_RESUME_KEY, parseAutoResume, type AutoResume } from "../../lib/agents/autoResume";
import { useT } from "../../state/languageStore";
import { pushErrorToast } from "../../state/toastStore";

/**
 * The `agent_pipeline_auto_resume` switch (TASK-016): whether a pipeline whose engine ran out of
 * quota waits for it and goes on by itself. On unless switched off — a pipeline is started to be
 * left alone — and the person's to switch off, because on an engine billed by use going on spends
 * with nobody watching.
 */
export function PipelineAutoResumeSetting() {
  const t = useT();
  const [mode, setMode] = useState<AutoResume | null>(null);

  useEffect(() => {
    let cancelled = false;
    void getSetting(AUTO_RESUME_KEY)
      // An unreadable setting is the default, which is what the backend reads it as too.
      .catch(() => null)
      .then((stored) => {
        if (!cancelled) setMode(parseAutoResume(stored));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const change = async (next: string) => {
    const previous = mode;
    const parsed = parseAutoResume(next);
    setMode(parsed);
    try {
      await setSetting(AUTO_RESUME_KEY, parsed);
    } catch (e: unknown) {
      setMode(previous);
      pushErrorToast(String(e));
    }
  };

  return (
    <div className="mb-4 flex items-start justify-between gap-4 rounded-md border border-[var(--cf-border)] px-3 py-2.5">
      <div className="min-w-0">
        <p className="text-body font-medium">{t("settings.pipelineAutoResume")}</p>
        <p className="mt-0.5 text-relaxed text-[var(--cf-text-muted)]">{t("settings.pipelineAutoResumeHint")}</p>
      </div>
      <Select
        size="sm"
        ariaLabel={t("settings.pipelineAutoResume")}
        value={mode ?? "on"}
        disabled={mode === null}
        onChange={(v) => void change(v)}
        options={[
          { value: "on", label: t("settings.pipelineAutoResumeOn") },
          { value: "off", label: t("settings.pipelineAutoResumeOff") },
        ]}
      />
    </div>
  );
}
