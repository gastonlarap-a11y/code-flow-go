import { useEffect, useRef, useState, type KeyboardEvent, type MouseEvent, type PointerEvent } from "react";
import { MoreVertical, StickyNote, Table2 } from "lucide-react";
import type { DbmlTableModel } from "../../lib/dbml/model";
import { HEADER_HEIGHT } from "../../lib/dbml/layout";
import { inlineEdit } from "../../lib/dbml/cardEdit";
import { useT } from "../../state/languageStore";
import type { DbmlCanvasEditing } from "./DbmlCanvas";

// The pieces a table card on `DbmlCanvas` is drawn from. They hold no canvas state: everything
// they do is reported back through their callbacks.

/**
 * The card's title bar: the drag handle, the table's note, and the way into its menu.
 *
 * It swaps from a `<button>` to a plain row while the name is being edited, because an `<input>`
 * inside a button is neither valid HTML nor reachable — the button swallows the click.
 */
export function TableHeader({
  table,
  editing,
  renaming,
  onStartRename,
  onEndRename,
  onOpenMenu,
  onPointerDown,
  onPointerMove,
  onPointerUp,
  onKeyDown,
  onShowNote,
  onShowNoteFromKeyboard,
  onHideNote,
}: {
  table: DbmlTableModel;
  editing: DbmlCanvasEditing | undefined;
  renaming: boolean;
  onStartRename: () => void;
  onEndRename: () => void;
  onOpenMenu: (event: MouseEvent<HTMLElement>) => void;
  onPointerDown: (event: PointerEvent<HTMLElement>) => void;
  onPointerMove: (event: PointerEvent<HTMLElement>) => void;
  onPointerUp: (event: PointerEvent<HTMLElement>) => void;
  onKeyDown: (event: KeyboardEvent<HTMLElement>) => void;
  onShowNote: (event: PointerEvent<HTMLElement>) => void;
  onShowNoteFromKeyboard: () => void;
  onHideNote: () => void;
}) {
  const t = useT();
  const chrome = "flex w-full items-center gap-1.5 border-b border-[var(--cf-border)] bg-[var(--cf-accent-soft)] px-2.5 text-left";

  if (renaming) {
    return (
      <div className={chrome} style={{ height: HEADER_HEIGHT }}>
        <Table2 size={14} className="shrink-0 text-[var(--cf-accent)]" />
        <InlineEdit
          value={table.name}
          label={t("dbml.table.rename")}
          onCommit={(next) => editing?.renameTable(table.key, next)}
          onDone={onEndRename}
        />
      </div>
    );
  }

  return (
    // The whole bar drags, so a press on the padding between the title and the badge moves the card
    // like a press on the title does. The button inside it is what the keyboard reaches.
    <div
      className={`${chrome} cursor-grab active:cursor-grabbing`}
      style={{ height: HEADER_HEIGHT }}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={onPointerUp}
      onPointerCancel={onPointerUp}
    >
      <button
        type="button"
        aria-label={`${t("dbml.moveTable")}: ${table.name}`}
        className="cf-focusable flex min-w-0 flex-1 items-center gap-1.5 self-stretch text-left"
        onKeyDown={onKeyDown}
        onPointerEnter={onShowNote}
        onPointerLeave={onHideNote}
        onDoubleClick={onStartRename}
      >
        <Table2 size={14} className="shrink-0 text-[var(--cf-accent)]" />
        <span className="truncate text-ui font-semibold text-[var(--cf-text)]">{table.name}</span>
        {table.note.length > 0 && (
          <NoteMark
            label={`${t("dbml.note")}: ${table.note}`}
            onFocus={onShowNoteFromKeyboard}
            onBlur={onHideNote}
          />
        )}
      </button>

      {table.schema !== "public" && (
        <span className="shrink-0 text-badge text-[var(--cf-text-muted)]">{table.schema}</span>
      )}

      {editing && (
        <button
          type="button"
          aria-label={`${t("dbml.table.menu")}: ${table.name}`}
          aria-haspopup="menu"
          className="cf-focusable shrink-0 rounded-[4px] p-0.5 text-[var(--cf-text-muted)] hover:bg-[color-mix(in_oklab,currentColor_calc(var(--cf-overlay-hover)*100%),transparent)] hover:text-[var(--cf-text)]"
          // A left click here opens the same menu the right click does: a click is what everyone
          // tries first, and the card's own left button is taken by the drag.
          onClick={onOpenMenu}
          onPointerDown={(event) => event.stopPropagation()}
        >
          <MoreVertical size={14} aria-hidden />
        </button>
      )}
    </div>
  );
}

/**
 * The mark that says "there is a note here".
 *
 * Focusable and labelled with the note itself, for the same reason every relationship line is: a
 * thing you can only learn by pointing at it is a thing a keyboard user never learns. It is not a
 * `<button>` — there is nothing to press — which is the same shape the lines use.
 */
export function NoteMark({
  label,
  onFocus,
  onBlur,
}: {
  label: string;
  onFocus: () => void;
  onBlur: () => void;
}) {
  return (
    <StickyNote
      size={11}
      role="img"
      tabIndex={0}
      aria-label={label}
      className="shrink-0 cursor-help text-[var(--cf-text-muted)] outline-none"
      onFocus={onFocus}
      onBlur={onBlur}
    />
  );
}

/**
 * One cell, being typed into.
 *
 * Enter and blur both commit, Escape abandons — and `done` is what keeps Enter from committing
 * twice, since the commit moves focus away and that blur would arrive right behind it.
 */
export function InlineEdit({
  value,
  label,
  onCommit,
  onDone,
}: {
  value: string;
  label: string;
  onCommit: (next: string) => void;
  onDone: () => void;
}) {
  const [draft, setDraft] = useState(value);
  const input = useRef<HTMLInputElement>(null);
  const done = useRef(false);

  // Selected, not just focused: the common edit is replacing the name, not appending to it.
  useEffect(() => {
    input.current?.select();
  }, []);

  const finish = (commit: boolean) => {
    if (done.current) return;
    done.current = true;
    const outcome = inlineEdit(draft, value);
    if (commit && outcome.kind === "commit") onCommit(outcome.value);
    onDone();
  };

  return (
    <input
      ref={input}
      autoFocus
      value={draft}
      aria-label={label}
      spellCheck={false}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={() => finish(true)}
      // The card is listening for arrow keys to nudge itself, and for Escape to close things.
      onKeyDown={(event) => {
        event.stopPropagation();
        if (event.key === "Enter") finish(true);
        if (event.key === "Escape") finish(false);
      }}
      onPointerDown={(event) => event.stopPropagation()}
      onDoubleClick={(event) => event.stopPropagation()}
      className="min-w-0 flex-1 rounded-[3px] border border-[var(--cf-accent)] bg-[var(--cf-bg)] px-1 py-0 font-mono text-badge text-[var(--cf-text)] outline-none"
    />
  );
}
