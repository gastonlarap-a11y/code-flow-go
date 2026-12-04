import { useState } from "react";
import { Check, Pencil, Trash2 } from "lucide-react";
import { IconButton } from "../common/IconButton";
import { useT } from "../../state/languageStore";

/**
 * What the person says about one line of an agent's changes, written under that line (AGT-024).
 *
 * Two faces: the text with its edit and remove buttons, or a field to write it in. Saving a blank
 * field removes the comment — there is nothing to keep.
 */
export function LineCommentNote({
  text,
  editing,
  onEdit,
  onSave,
}: {
  text: string;
  editing: boolean;
  onEdit: () => void;
  /** Called with what was written; blank means "remove". */
  onSave: (text: string) => void;
}) {
  const t = useT();
  const [draft, setDraft] = useState(text);

  if (!editing) {
    return (
      <div className="flex items-start gap-2 border-l-2 border-[var(--cf-accent)] bg-[var(--cf-accent-soft)] px-3 py-1 font-sans">
        <p className="min-w-0 flex-1 whitespace-pre-wrap break-words text-ui text-[var(--cf-text)]">{text}</p>
        <IconButton label="agents.comment.edit" icon={Pencil} onClick={onEdit} />
        <IconButton label="agents.comment.remove" icon={Trash2} onClick={() => onSave("")} />
      </div>
    );
  }

  return (
    <div className="flex items-start gap-2 border-l-2 border-[var(--cf-accent)] bg-[var(--cf-accent-soft)] px-3 py-1 font-sans">
      <textarea
        autoFocus
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          // Enter saves, as in a chat; Shift+Enter is a line break. Escape leaves it as it was.
          if (e.key === "Enter" && !e.shiftKey) {
            e.preventDefault();
            onSave(draft);
          } else if (e.key === "Escape") {
            e.stopPropagation(); // the dialog around this closes on Escape
            onSave(text);
          }
        }}
        rows={2}
        aria-label={t("agents.comment.field")}
        placeholder={t("agents.comment.placeholder")}
        className="min-w-0 flex-1 resize-y rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]"
      />
      <IconButton label="agents.comment.save" icon={Check} onClick={() => onSave(draft)} />
    </div>
  );
}
