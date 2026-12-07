import { CornerDownRight } from "lucide-react";
import { Button } from "../common/Button";
import { PENDING_ACTION, PENDING_TARGET, PENDING_TEXT, type PendingItem } from "../../lib/agents/pending";
import { folderName } from "../../lib/agents/taskDetail";
import { useT } from "../../state/languageStore";

/**
 * What a task still needs from the person, said once at the top of its detail (TASK-044), each
 * line with the way to it. It decides nothing itself: it is where the person reads what is left
 * instead of finding it turn by turn, tab by tab.
 */
export function PendingStrip({ items, onGo }: { items: readonly PendingItem[]; onGo: (item: PendingItem) => void }) {
  const t = useT();
  if (items.length === 0) return null;
  return (
    <section className="rounded-md border border-[var(--cf-warning)] p-2" aria-label={t("tasks.pending.title")}>
      <h3 className="text-badge font-semibold text-[var(--cf-text)]">{t("tasks.pending.title")}</h3>
      <ul className="mt-1 flex flex-col gap-1">
        {items.map((item) => (
          <li key={item.kind === "folder" ? `folder\n${item.folder}` : item.kind} className="flex items-center gap-2 text-ui">
            <span className="min-w-0 flex-1 break-words">
              {t(PENDING_TEXT[item.kind], {
                n: "n" in item ? item.n : 0,
                folder: item.kind === "folder" ? folderName(item.folder) : "",
              })}
            </span>
            <Button size="sm" icon={CornerDownRight} onClick={() => onGo(item)}>
              {t(PENDING_ACTION[PENDING_TARGET[item.kind]])}
            </Button>
          </li>
        ))}
      </ul>
    </section>
  );
}
