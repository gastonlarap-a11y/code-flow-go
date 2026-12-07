import { EngineModelField } from "./EngineModelField";
import { EffortField } from "./EffortField";
import { effortLevels } from "../../lib/agents/effort";

/**
 * A model and the effort it is asked for, side by side (TASK-034): the two are one choice — what
 * an agent thinks with — and are read together everywhere they are shown.
 *
 * The effort is drawn only for an engine that takes one; the model then has the row to itself.
 */
export function ModelEffortFields({
  engine,
  model,
  effort,
  onModel,
  onEffort,
  modelDefault,
  effortDefault,
  effortLabel,
  size = "md",
}: {
  engine: string;
  model: string;
  effort: string;
  onModel: (model: string) => void;
  onEffort: (effort: string) => void;
  modelDefault: string;
  effortDefault: string;
  /** What the effort's list is called, for a reader that cannot see where it sits. */
  effortLabel: string;
  size?: "sm" | "md";
}) {
  return (
    <div className="flex min-w-0 items-start gap-2">
      <div className="min-w-0 flex-1">
        <EngineModelField size={size} engine={engine} value={model} onChange={onModel} defaultLabel={modelDefault} />
      </div>
      {effortLevels(engine).length > 0 && (
        <div className="w-36 shrink-0">
          <EffortField size={size} engine={engine} value={effort} onChange={onEffort} defaultLabel={effortDefault} ariaLabel={effortLabel} />
        </div>
      )}
    </div>
  );
}
