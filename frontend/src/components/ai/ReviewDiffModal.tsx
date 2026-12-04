import { useEffect, useMemo, useState, type ReactNode } from "react";
import { Modal } from "../common/Modal";
import { BouncingDots } from "../common/BouncingDots";
import { DiffView, type DiffNotes } from "../git/DiffView";
import { getReviewRunDiff } from "../../lib/ipc/commands";
import { placeFindings } from "../../lib/findingPlacement";
import { locationLabel, type AnalysisFinding } from "../../lib/parseAnalysis";
import { useT } from "../../state/languageStore";
import type { FileDiffInfo } from "../../types/domain";

/** What the load came back with. `unknown` is a run that cannot say what it judged. */
type Loaded =
  | { state: "loading" }
  | { state: "ready"; files: FileDiffInfo[] }
  | { state: "unknown" }
  | { state: "failed"; message: string };

/**
 * A saved review's findings, written into the change it judged (REVIEW-049).
 *
 * The cards are the caller's — the same ones the panel lists, with the same actions — so a finding
 * marked or asked about here is the finding marked or asked about there. This component only
 * decides where each one goes.
 */
export function ReviewDiffModal({
  runId,
  title,
  findings,
  renderFinding,
  onClose,
}: {
  runId: string;
  title: string;
  findings: AnalysisFinding[];
  renderFinding: (finding: AnalysisFinding) => ReactNode;
  onClose: () => void;
}) {
  const t = useT();
  const [loaded, setLoaded] = useState<Loaded>({ state: "loading" });

  useEffect(() => {
    let cancelled = false;
    getReviewRunDiff(runId)
      .then((files) => {
        if (!cancelled) setLoaded(files ? { state: "ready", files } : { state: "unknown" });
      })
      .catch((e: unknown) => {
        if (!cancelled) setLoaded({ state: "failed", message: String(e) });
      });
    return () => {
      cancelled = true;
    };
  }, [runId]);

  const files = loaded.state === "ready" ? loaded.files : null;
  const placement = useMemo(() => (files ? placeFindings(files, findings) : null), [files, findings]);

  const notes = useMemo<DiffNotes | undefined>(() => {
    if (!placement) return undefined;
    const block = (items: AnalysisFinding[], heading?: string) => (
      // Sans-serif and unselectable chrome inside a monospace, selectable diff: the note is about
      // the code, not part of it.
      <div className="space-y-2 border-y border-[var(--cf-border)] bg-[var(--cf-surface)] px-3 py-2 font-sans">
        {heading && <p className="text-badge text-[var(--cf-text-muted)]">{heading}</p>}
        {items.map((finding) => (
          <div key={finding.id}>{renderFinding(finding)}</div>
        ))}
      </div>
    );
    return {
      line: (path, newLine) => {
        const items = placement.inline.get(path)?.get(newLine);
        return items ? block(items) : null;
      },
      file: (path) => {
        const items = placement.offscreen.get(path);
        return items ? block(items, t("review.diffOffscreen")) : null;
      },
    };
  }, [placement, renderFinding, t]);

  return (
    <Modal titleText={title} size="3xl" scroll fill onClose={onClose}>
      <div className="-mx-4 -my-4 flex h-full flex-col">
        {loaded.state === "loading" && (
          <div className="flex h-full items-center justify-center">
            <BouncingDots />
          </div>
        )}
        {loaded.state === "failed" && <p className="p-4 text-ui text-[var(--cf-danger)]">{loaded.message}</p>}
        {loaded.state === "unknown" && (
          <p className="p-4 text-ui text-[var(--cf-text-muted)]">{t("review.diffUnknown")}</p>
        )}
        {files && placement && (
          <>
            {placement.elsewhere.length > 0 && (
              <div className="max-h-[40%] shrink-0 space-y-2 overflow-auto border-b border-[var(--cf-border)] px-3 py-2">
                <p className="text-badge text-[var(--cf-text-muted)]">{t("review.diffElsewhere")}</p>
                {placement.elsewhere.map((finding) => (
                  <div key={finding.id}>
                    {finding.location && (
                      <p className="font-mono text-badge text-[var(--cf-text-muted)]">{locationLabel(finding.location)}</p>
                    )}
                    {renderFinding(finding)}
                  </div>
                ))}
              </div>
            )}
            <div className="min-h-0 flex-1">
              <DiffView files={files} notes={notes} />
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}
