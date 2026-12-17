import { RefreshCw, ShieldAlert } from "lucide-react";
import { Button } from "../common/Button";
import { useT } from "../../state/languageStore";
import { useRepoStore } from "../../state/repoStore";

/**
 * Says that the operating system will not let CoraFlow open the project's folder, and what to do
 * about it (XLANG-021) — in place of the git views vanishing, or a toast on every read.
 *
 * Under the section tabs, over whichever view is open: every view of the project reads the same
 * folder, so the explanation belongs to none of them in particular. "Try again" opens the project
 * afresh, which is what picks a granted permission back up.
 */
export function FolderAccessNotice() {
  const t = useT();
  const path = useRepoStore((s) => s.accessDeniedPath);
  if (path === null) return null;

  const retry = () => {
    void useRepoStore.getState().setRepoPath(path);
  };

  return (
    <div
      role="alert"
      className="flex shrink-0 items-start gap-2 rounded-md border border-[var(--cf-border)] bg-[color-mix(in_oklab,var(--cf-warning)_8%,transparent)] px-3 py-2"
    >
      <ShieldAlert size={14} className="mt-0.5 shrink-0 text-[var(--cf-warning)]" aria-hidden />
      <p className="min-w-0 flex-1 text-badge leading-relaxed text-[var(--cf-text-muted)]">
        <span className="font-medium text-[var(--cf-text)]">{t("folderAccess.title")}. </span>
        <span className="break-words">{t("folderAccess.hint", { path })}</span>
      </p>
      <Button size="sm" icon={RefreshCw} onClick={retry}>
        {t("folderAccess.retry")}
      </Button>
    </div>
  );
}
