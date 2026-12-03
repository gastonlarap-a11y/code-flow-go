import { GitCommitHorizontal, RotateCcw } from "lucide-react";
import { useRepoStore } from "../../state/repoStore";
import { useT } from "../../state/languageStore";
import { confirmAction } from "../../state/confirmStore";
import { CollapsibleSection } from "../common/CollapsibleSection";
import { IconButton } from "../common/IconButton";

/** Local-only commits above the Changes lists, undoable one at a time from the newest. */
export function UnpushedCommitsSection() {
  const unpushedCommits = useRepoStore((s) => s.unpushedCommits);
  const undoCommit = useRepoStore((s) => s.undoCommit);
  const busy = useRepoStore((s) => s.busy);
  const t = useT();

  if (unpushedCommits.length === 0) return null;

  return (
    <div className="mb-3">
      <CollapsibleSection
        icon={GitCommitHorizontal}
        title={t("changes.unpushedCommits", { n: unpushedCommits.length })}
        defaultOpen
      >
        <p className="mb-1.5 px-1 text-badge text-[var(--cf-text-muted)]">{t("changes.unpushedHint")}</p>
        <div className="space-y-0.5">
          {unpushedCommits.map((c, i) => (
            <div
              key={c.id}
              className="flex items-center gap-2 rounded-md px-1.5 py-1 text-ui hover:bg-overlay-hover"
            >
              <span className="flex-1 min-w-0 truncate">{c.summary}</span>
              <span className="shrink-0 font-mono text-badge text-[var(--cf-text-muted)]">{c.short_id}</span>
              {/* Only the newest commit can be undone, and the label says so on the others rather
                  than leaving a dead control with no explanation. */}
              <IconButton
                label={i === 0 ? "changes.undoThis" : "changes.undoAboveFirst"}
                icon={RotateCcw}
                variant="danger"
                disabled={i !== 0 || busy}
                onClick={async () => {
                  if (await confirmAction(t("changes.undoConfirm", { summary: c.summary }))) {
                    void undoCommit(c.id);
                  }
                }}
                className="shrink-0"
              />
            </div>
          ))}
        </div>
      </CollapsibleSection>
    </div>
  );
}
