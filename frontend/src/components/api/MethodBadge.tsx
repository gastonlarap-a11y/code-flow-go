import { badgeColor, badgeLabel } from "./methodStyle";
import type { ApiProtocol } from "../../types/api";

/**
 * The little uppercase tag in front of every request row — a verb for HTTP, the protocol name for
 * everything else. Colour and wording come from `methodStyle` so the tree, the tab strip, the
 * history list and the URL bar can never disagree about what a POST looks like.
 */
export function MethodBadge({ protocol, method }: { protocol: ApiProtocol; method: string }) {
  return (
    <span
      className="w-[38px] shrink-0 truncate text-right font-mono text-badge font-bold uppercase leading-none tracking-tight"
      style={{ color: badgeColor(protocol, method) }}
    >
      {badgeLabel(protocol, method)}
    </span>
  );
}
