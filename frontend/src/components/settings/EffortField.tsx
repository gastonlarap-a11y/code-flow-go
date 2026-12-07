import { Select } from "../common/Select";
import { useT } from "../../state/languageStore";
import { EFFORT_LABEL, effortFor, effortLevels } from "../../lib/agents/effort";

/**
 * The reasoning effort a model is asked for (AI-064), chosen from the levels its engine takes.
 *
 * `value` is the level, "" for the default the caller names in `defaultLabel`. An engine that
 * takes none draws nothing: there is no choice to make, and an effort kept from another engine is
 * dropped when the turn starts. One kept that this engine does not take reads as the default, which
 * is what it will run at.
 */
export function EffortField({
  engine,
  value,
  onChange,
  defaultLabel,
  ariaLabel,
  size = "md",
}: {
  engine: string;
  value: string;
  onChange: (effort: string) => void;
  defaultLabel: string;
  ariaLabel?: string;
  size?: "sm" | "md";
}) {
  const t = useT();
  const levels = effortLevels(engine);
  if (levels.length === 0) return null;

  return (
    <Select
      size={size}
      value={effortFor(engine, value)}
      onChange={onChange}
      ariaLabel={ariaLabel ?? t("effort.label")}
      options={[
        { value: "", label: defaultLabel },
        ...levels.map((level) => {
          const key = EFFORT_LABEL[level];
          return { value: level, label: key ? t(key) : level };
        }),
      ]}
    />
  );
}
