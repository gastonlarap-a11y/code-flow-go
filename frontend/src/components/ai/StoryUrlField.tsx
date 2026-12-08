import { BookOpenText } from "lucide-react";
import { isStoryUrl } from "../../lib/storyUrl";
import { useT } from "../../state/languageStore";

/**
 * The optional address of the user story a review should keep in mind (STORY-004).
 *
 * One field and nothing else: no linking, no picker, no cache. Whatever is pasted is read when the
 * review starts and handed to the model; left empty, the review runs as it always did. An address
 * that cannot be one says so under the field, and the panel holding it does not start a run.
 */
export function StoryUrlField({
  value,
  onChange,
  disabled,
  className = "",
}: {
  value: string;
  onChange: (value: string) => void;
  disabled: boolean;
  className?: string;
}) {
  const t = useT();
  const invalid = value.trim() !== "" && !isStoryUrl(value);

  return (
    <div className={className}>
      <label className="flex items-center gap-2 rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1">
        <BookOpenText size={13} className="shrink-0 text-[var(--cf-text-muted)]" aria-hidden />
        <input
          type="url"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          disabled={disabled}
          placeholder={t("story.placeholder")}
          aria-label={t("story.label")}
          aria-invalid={invalid}
          spellCheck={false}
          className="min-w-0 flex-1 bg-transparent text-ui outline-none disabled:opacity-50"
        />
      </label>
      <p
        className={`mt-1 text-badge ${invalid ? "text-[var(--cf-danger)]" : "text-[var(--cf-text-muted)]"}`}
      >
        {t(invalid ? "story.invalid" : "story.hint")}
      </p>
    </div>
  );
}
