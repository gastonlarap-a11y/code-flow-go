import { useEffect, useState } from "react";
import { Link2, MessageCircle, ShieldCheck, Sparkles, Zap } from "lucide-react";
import { Tooltip } from "../common/Tooltip";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { usePrStore } from "../../state/prStore";
import { useT } from "../../state/languageStore";
import { useLatestRef } from "../../lib/ui/useLatestRef";

const MENU_ITEM =
  "flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-body text-[var(--cf-text)] hover:bg-overlay-hover disabled:opacity-40 disabled:hover:bg-transparent";

function AiActionsList({ onClose }: { onClose: () => void }) {
  const t = useT();
  const openAiPanel = useUiStore((s) => s.openAiPanel);
  const openPrLinkModal = useUiStore((s) => s.openPrLinkModal);
  const setActiveView = useUiStore((s) => s.setActiveView);
  const project = useWorkspaceStore((s) => s.activeProject());
  const selectedPr = usePrStore((s) => s.selectedPr);
  const reviewPr = usePrStore((s) => s.reviewPr);
  const onCloseRef = useLatestRef(onClose);

  // Escape closes it, as it does WorkspaceMenu and the usage popover; a click outside already did.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") onCloseRef.current();
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [onCloseRef]);

  const openChat = () => {
    openAiPanel();
    onClose();
  };

  const reviewFromLink = () => {
    openPrLinkModal();
    onClose();
  };

  const openReviews = () => {
    setActiveView("review");
    onClose();
  };

  // Same rule as the PR panel: a merged or closed pull request is settled and takes no more
  // actions. Without this the menu would be a way around the panel's own lock.
  const prSettled = selectedPr?.status === "merged" || selectedPr?.status === "closed";

  const reviewCurrentPr = () => {
    if (!project || !selectedPr || prSettled) return;
    openAiPanel();
    reviewPr({ kind: "project", projectId: project.id }, selectedPr.id);
    onClose();
  };

  return (
    <>
      <div className="fixed inset-0 z-10" onClick={onClose} />
      {/* Opens upward and right-aligned: the trigger sits near the right end of the status bar. */}
      <div className="absolute right-0 bottom-full z-20 mb-1 w-60 rounded-lg border border-[var(--cf-border)] bg-[var(--cf-surface-raised)] p-1 shadow-[var(--cf-shadow)]">
        <button onClick={openChat} className={MENU_ITEM}>
          <MessageCircle size={14} aria-hidden />
          {t("titlebar.openChat")}
        </button>
        {/* The reason this entry is dead has to reach the user, and a disabled button fires no
            pointer events — so the tooltip anchors on the wrapper, not on the button. */}
        <Tooltip label={prSettled ? t("pr.stateLockedHint") : ""}>
          <span className="block">
            <button onClick={reviewCurrentPr} disabled={!selectedPr || prSettled} className={MENU_ITEM}>
              <Sparkles size={14} aria-hidden />
              <span className="min-w-0 flex-1 truncate">
                {selectedPr
                  ? t("titlebar.reviewCurrentPr", { title: selectedPr.title })
                  : t("titlebar.noPrSelected")}
              </span>
            </button>
          </span>
        </Tooltip>
        {/* Works with no project open and no PR selected — that's the point: the link is the
            only input needed. */}
        <button onClick={reviewFromLink} className={MENU_ITEM}>
          <Link2 size={14} aria-hidden />
          {t("prLink.menuItem")}
        </button>
        {/* The history of what was reviewed lives in its own module now; this is the menu's way
            there. Needs a git project, like the module itself. */}
        <div className="my-1 border-t border-[var(--cf-border)]" />
        <button onClick={openReviews} disabled={!project} className={MENU_ITEM}>
          <ShieldCheck size={14} aria-hidden />
          {t("review.open")}
        </button>
      </div>
    </>
  );
}

/** The "AI actions" trigger and its menu: chat, review the selected PR, review from a link. */
export function AiActionsMenu() {
  const t = useT();
  const [open, setOpen] = useState(false);

  return (
    <div className="relative">
      <button
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="true"
        aria-expanded={open}
        className="cf-focusable flex h-6 items-center gap-1.5 rounded-control px-2 text-ui font-medium text-[var(--cf-text)] transition-colors hover:bg-overlay-hover"
      >
        <Zap size={14} aria-hidden />
        {t("titlebar.aiActions")}
      </button>
      {open && <AiActionsList onClose={() => setOpen(false)} />}
    </div>
  );
}
