import { CloudOff, History, RefreshCw } from "lucide-react";
import { Button } from "../common/Button";
import { fetchNow } from "../../lib/gitActions";
import { fetchAge, isRemoteStale } from "../../lib/lastFetch";
import { useNow } from "../../lib/ui/useNow";
import { useT } from "../../state/languageStore";
import { useRepoStore } from "../../state/repoStore";

/**
 * Says, above the graph, that what it shows of the remote is old (GIT-056) — or that the fetch
 * made on opening the repository could not be made — with the fetch one click away.
 *
 * The graph draws remote branches where the last fetch left them. Days later that is no longer
 * where they are, and nothing on a commit row can say so: the row is correct, it is the picture
 * that is old. Shown only then; a repository fetched within the day, or with no remote, has no
 * strip at all.
 */
export function StaleRemoteNotice() {
  const t = useT();
  const now = useNow();
  const lastFetchAt = useRepoStore((s) => s.lastFetchAt);
  const failure = useRepoStore((s) => s.fetchOnOpenError);
  const hasRemote = useRepoStore((s) => s.remotes.length > 0);
  const fetching = useRepoStore((s) => s.remoteOp === "fetch");
  const busy = useRepoStore((s) => s.remoteOp !== null);

  const stale = isRemoteStale(lastFetchAt, now);
  if (!hasRemote || (!stale && !failure)) return null;

  const age = fetchAge(lastFetchAt, now);
  const Icon = failure ? CloudOff : History;

  return (
    <div
      role="status"
      className="flex shrink-0 items-center gap-2 border-b border-[var(--cf-border)] bg-[color-mix(in_oklab,var(--cf-warning)_8%,transparent)] px-3 py-1.5"
    >
      <Icon size={14} className="shrink-0 text-[var(--cf-warning)]" aria-hidden />
      <p className="min-w-0 flex-1 text-badge leading-relaxed text-[var(--cf-text-muted)]">
        {stale && age && (
          <span className="font-medium text-[var(--cf-text)]">{t("graph.staleRemote", { ago: t(age.key, { n: age.n }) })} </span>
        )}
        {failure ? <span className="break-words">{t("graph.fetchOnOpenFailed", { why: failure })}</span> : t("graph.staleRemoteHint")}
      </p>
      <Button size="sm" icon={RefreshCw} pending={fetching} disabled={busy} onClick={fetchNow}>
        {t("statusbar.fetch")}
      </Button>
    </div>
  );
}
