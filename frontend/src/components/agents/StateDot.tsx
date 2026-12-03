import { STATE_LOOK, type AgentDisplayState } from "../../lib/agents/status";
import { Tooltip } from "../common/Tooltip";

/** A console's state as a coloured dot, named for screen readers and in a tooltip. */
export function StateDot({ state, label }: { state: AgentDisplayState; label: string }) {
  const look = STATE_LOOK[state];
  return (
    <Tooltip label={label}>
      <span role="img" aria-label={label} className="relative inline-flex h-2.5 w-2.5 shrink-0">
        {look.pulse && (
          <span
            aria-hidden
            className="absolute inset-0 animate-ping rounded-full opacity-60 motion-reduce:animate-none"
            style={{ background: look.color }}
          />
        )}
        <span aria-hidden className="relative h-2.5 w-2.5 rounded-full" style={{ background: look.color }} />
      </span>
    </Tooltip>
  );
}
