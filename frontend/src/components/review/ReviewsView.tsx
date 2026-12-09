import { GitPullRequest, Link2, ShieldCheck, Sparkles } from "lucide-react";
import { Button } from "../common/Button";
import { PanelHeader } from "../common/PanelHeader";
import { CARD } from "../common/panelChrome";
import { ReviewMemoriesSettings } from "../settings/ReviewMemoriesSettings";
import { useAiPanelStore } from "../../state/aiPanelStore";
import { usePrStore } from "../../state/prStore";
import { OpenPullRequests } from "./OpenPullRequests";
import { useUiStore } from "../../state/uiStore";
import { useWorkspaceStore } from "../../state/workspaceStore";
import { useT } from "../../state/languageStore";

/**
 * Code → Reviews: the selected repository's saved AI reviews, and the two ways to start one.
 *
 * Review had no place of its own. Starting one meant the header's AI menu, a tab of the AI panel,
 * or the PR list in the repo panel; reading an old one meant Settings → PR review → Memory, which
 * lists the whole workspace. This puts the history where the code is, filtered to the open
 * repository.
 *
 * It **starts** reviews in the AI panel rather than hosting them. The panel is where a review runs,
 * streams and is followed up on, and moving that here would give the same run two homes (the
 * panel's tabs are the decision UX-REDESIGN phase B made, and it stands). The buttons open the
 * panel on the right tab. The repository's open pull requests are listed here, above the history,
 * because picking one is what the panel's PR review waits for.
 */
export function ReviewsView() {
  const t = useT();
  const project = useWorkspaceStore((s) => s.activeProject());
  const openAiPanel = useUiStore((s) => s.openAiPanel);
  const showPr = useAiPanelStore((s) => s.showPr);
  const showAnalyze = useAiPanelStore((s) => s.showAnalyze);
  const openPrLinkModal = useUiStore((s) => s.openPrLinkModal);
  const selectedPr = usePrStore((s) => s.selectedPr);

  // App.tsx mounts repo modules only with a project open; this is the type system asking, not a
  // state a person can reach.
  if (!project) return null;

  return (
    <div className={`flex h-full flex-col overflow-hidden ${CARD}`}>
      <PanelHeader
        title="nav.module.review"
        icon={ShieldCheck}
        actions={
          <>
            <Button
              variant="secondary"
              icon={Sparkles}
              onClick={() => {
                openAiPanel();
                showAnalyze({ run: true });
              }}
            >
              {t("review.analyze")}
            </Button>
            {/* With a PR picked this goes to its review; with none it asks for a link. It used to open
                the panel's PR tab regardless, which with no PR is disabled and showed the chat. */}
            {selectedPr ? (
              <Button
                variant="primary"
                icon={GitPullRequest}
                onClick={() => {
                  openAiPanel();
                  showPr();
                }}
              >
                {t("review.reviewPr")}
              </Button>
            ) : (
              <Button variant="primary" icon={Link2} onClick={openPrLinkModal}>
                {t("prLink.menuItem")}
              </Button>
            )}
          </>
        }
      />
      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        <div className="mx-auto max-w-3xl">
          <OpenPullRequests project={project} />
          <ReviewMemoriesSettings projectId={project.id} />
        </div>
      </div>
    </div>
  );
}
