import { Select } from "../common/Select";
import { FETCH_ON_OPEN_CHOICES } from "../../lib/lastFetch";
import { useT } from "../../state/languageStore";
import type { TranslationKey } from "../../lib/i18n/translations";
import type { ProjectFetchOnOpen } from "../../types/domain";

/** The Select's value for "follow the setting": it takes strings, and the mode for that is null. */
const DEFAULT = "default";

/**
 * Picks a project's answer to "fetch when I am opened?" (GIT-056): follow the setting, always, or
 * never. With `value` undefined it is the picker for a whole workspace — it shows no choice of its
 * own, only a placeholder, because the projects under it may differ.
 */
export function FetchOnOpenSelect({
  value,
  label,
  onChange,
}: {
  value: ProjectFetchOnOpen | null | undefined;
  /** What the control is, for a screen reader; also the placeholder of the workspace's picker. */
  label: TranslationKey;
  onChange: (mode: ProjectFetchOnOpen | null) => void;
}) {
  const t = useT();
  return (
    // The Select fills whatever holds it; this is what gives it a width beside a project's name.
    <div className="w-48 shrink-0">
      <Select
        size="sm"
        value={value === undefined ? "" : (value ?? DEFAULT)}
        ariaLabel={t(label)}
        placeholder={t(label)}
        onChange={(picked) => {
          const choice = FETCH_ON_OPEN_CHOICES.find(({ mode }) => (mode ?? DEFAULT) === picked);
          if (choice) onChange(choice.mode);
        }}
        options={FETCH_ON_OPEN_CHOICES.map(({ mode, labelKey }) => ({ value: mode ?? DEFAULT, label: t(labelKey) }))}
      />
    </div>
  );
}
