import { useRef, useState, type ClipboardEvent, type KeyboardEvent } from "react";
import {
  Bookmark,
  BookmarkPlus,
  Clock,
  Cpu,
  Eraser,
  History,
  ImageIcon,
  Minimize2,
  OctagonX,
  SendHorizontal,
  ShieldCheck,
  Trash2,
  X,
} from "lucide-react";
import type { AgentContextUsage, TerminalStatus } from "../../types/domain";
import {
  BAR_MODELS,
  barActions,
  completeMention,
  composerCli,
  contextLevel,
  matchFiles,
  mentionAt,
  modelInput,
  tokens,
  type BarAction,
  type ComposerCli,
} from "../../lib/agents/composer";
import { listRepoFiles, saveAgentAttachment } from "../../lib/ipc/commands";
import { useAgentsStore, type AgentSession } from "../../state/agentsStore";
import { useAgentComposerStore } from "../../state/agentComposerStore";
import { useT } from "../../state/languageStore";
import { pushErrorToast, useToastStore } from "../../state/toastStore";
import type { TranslationKey } from "../../lib/i18n/translations";
import { IconButton } from "../common/IconButton";
import { Tooltip } from "../common/Tooltip";
import { TextArea } from "../common/TextArea";
import { ContextMenu, type MenuItem } from "../common/ContextMenu";
import { FileTypeIcon } from "../common/FileTypeIcon";
import { ConversationsDialog } from "./ConversationsDialog";

const ACTION_ICON: Record<BarAction["id"], typeof OctagonX> = {
  interrupt: OctagonX,
  compact: Minimize2,
  clear: Eraser,
  mode: ShieldCheck,
};

const ACTION_LABEL: Record<BarAction["id"], TranslationKey> = {
  interrupt: "agents.barInterrupt",
  compact: "agents.barCompact",
  clear: "agents.barClear",
  mode: "agents.barMode",
};

/** Claude Code's permission modes, as the bar names them; another is shown as it was reported. */
const MODE_LABEL: Record<string, TranslationKey> = {
  default: "agents.mode_default",
  acceptEdits: "agents.mode_acceptEdits",
  plan: "agents.mode_plan",
  auto: "agents.mode_auto",
  bypassPermissions: "agents.mode_bypassPermissions",
};

/** An image file's extension, by its type; null for one an agent does not read. */
const IMAGE_EXT: Record<string, string> = { "image/png": "png", "image/jpeg": "jpg", "image/gif": "gif", "image/webp": "webp" };

function readBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const url = typeof reader.result === "string" ? reader.result : "";
      resolve(url.slice(url.indexOf(",") + 1));
    };
    reader.onerror = () => reject(reader.error ?? new Error("the image could not be read"));
    reader.readAsDataURL(file);
  });
}

/**
 * Under a running agent console: its bar (AGT-054) — stop the turn, compact, a new conversation,
 * the permission mode, the model, how full the context is, its past conversations — and the
 * composer (AGT-053), where a prompt is written with `@file`, pasted images and the prompts the
 * person saved, and sent now or when the turn ends (AGT-056).
 */
export function AgentPrompt({ session, status }: { session: AgentSession; status: TerminalStatus | undefined }) {
  const cli = composerCli(session.command);
  if (!cli || !session.sessionId) return null;
  return <PromptArea session={session} sessionId={session.sessionId} cli={cli} status={status} />;
}

function PromptArea({
  session,
  sessionId,
  cli,
  status,
}: {
  session: AgentSession;
  sessionId: string;
  cli: ComposerCli;
  status: TerminalStatus | undefined;
}) {
  const t = useT();
  const key = session.key;
  const draft = useAgentComposerStore((s) => s.drafts[key] ?? "");
  const images = useAgentComposerStore((s) => s.images[key]);
  const queue = useAgentComposerStore((s) => s.queues[key]);
  const history = useAgentComposerStore((s) => s.history);
  const saved = useAgentComposerStore((s) => s.saved);
  const linked = useAgentsStore((s) => s.syncKeys.includes(key) && s.syncKeys.length > 1);
  const composer = useAgentComposerStore.getState();
  const areaRef = useRef<HTMLTextAreaElement>(null);

  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null);
  const [conversations, setConversations] = useState(false);
  /** The mode shown when the mode button was last pressed, until the agent reports the new one. */
  const [switchedFrom, setSwitchedFrom] = useState<string | null>(null);
  // Where ↑ has walked back to in the history; -1 is the draft being written.
  const [recall, setRecall] = useState(-1);
  // The `@file` being typed, and the files it offers (read once per folder, on the first `@`).
  const [mention, setMention] = useState<{ start: number; query: string; index: number } | null>(null);
  const [files, setFiles] = useState<{ cwd: string; list: string[] } | null>(null);
  const offered = mention && files?.cwd === session.cwd ? matchFiles(files.list, mention.query) : [];

  const write = (data: string) => useAgentsStore.getState().write(key, data);

  const submit = () => {
    setMention(null);
    setRecall(-1);
    if (composer.submit(key) === "queued") useToastStore.getState().pushToast(t("agents.promptQueued"), "info");
  };

  const watchMention = (text: string, caret: number) => {
    const found = mentionAt(text, caret);
    if (!found) {
      setMention(null);
      return;
    }
    setMention((held) => ({ ...found, index: held?.start === found.start ? Math.min(held.index, 7) : 0 }));
    if (files?.cwd !== session.cwd) {
      listRepoFiles(session.cwd)
        .then((list) => setFiles({ cwd: session.cwd, list }))
        // Not a repository, or git failed: `@` still types, it just offers nothing.
        .catch(() => setFiles({ cwd: session.cwd, list: [] }));
    }
  };

  const accept = (path: string) => {
    const area = areaRef.current;
    if (!mention || !area) return;
    const next = completeMention(draft, mention.start, area.selectionStart, path);
    composer.setDraft(key, next.text);
    setMention(null);
    requestAnimationFrame(() => area.setSelectionRange(next.caret, next.caret));
  };

  const onKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (mention && offered.length > 0) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        const step = e.key === "ArrowDown" ? 1 : -1;
        setMention({ ...mention, index: (mention.index + step + offered.length) % offered.length });
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        accept(offered[mention.index] ?? offered[0] ?? "");
        return;
      }
    }
    if (e.key === "Escape" && mention) {
      e.preventDefault();
      setMention(null);
      return;
    }
    if (e.key === "Enter" && (!e.shiftKey || e.metaKey || e.ctrlKey)) {
      e.preventDefault();
      submit();
      return;
    }
    // ↑ on an empty draft, or while walking the history, brings back what was sent before — as a
    // shell does, from the first line only, so a recalled prompt of several lines can be moved in.
    const { selectionStart, selectionEnd, value } = e.currentTarget;
    const collapsed = selectionStart === selectionEnd;
    const onFirstLine = collapsed && !value.slice(0, selectionStart).includes("\n");
    const onLastLine = collapsed && !value.slice(selectionEnd).includes("\n");
    if (e.key === "ArrowUp" && (draft === "" || (recall >= 0 && onFirstLine)) && history.length > 0) {
      e.preventDefault();
      const next = Math.min(recall + 1, history.length - 1);
      setRecall(next);
      composer.setDraft(key, history[next] ?? "");
      return;
    }
    if (e.key === "ArrowDown" && recall >= 0 && onLastLine) {
      e.preventDefault();
      const next = recall - 1;
      setRecall(next);
      composer.setDraft(key, next >= 0 ? (history[next] ?? "") : "");
    }
  };

  const onPaste = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    const pictures = [...e.clipboardData.files].filter((file) => IMAGE_EXT[file.type]);
    if (pictures.length === 0) return;
    e.preventDefault();
    for (const picture of pictures) {
      void readBase64(picture)
        .then((data) => saveAgentAttachment(sessionId, data, IMAGE_EXT[picture.type] ?? "png"))
        .then((path) => composer.addImage(key, path))
        .catch((error: unknown) => pushErrorToast(String(error)));
    }
  };

  const openMenu = (e: { currentTarget: HTMLElement }, items: MenuItem[]) => {
    const rect = e.currentTarget.getBoundingClientRect();
    setMenu({ x: rect.left, y: rect.top, items });
  };

  const savedMenu = (removing: boolean): MenuItem[] => {
    if (removing) {
      return saved.map((prompt) => ({
        label: prompt.text,
        icon: Trash2,
        danger: true,
        onClick: () => void composer.deleteSaved(prompt.id).catch((error: unknown) => pushErrorToast(String(error))),
      }));
    }
    const items: MenuItem[] = saved.map((prompt) => ({
      label: prompt.text,
      icon: Bookmark,
      onClick: () => composer.appendToDraft(key, prompt.text),
    }));
    if (draft.trim()) {
      items.push({
        label: t("agents.promptSave"),
        icon: BookmarkPlus,
        separated: items.length > 0,
        onClick: () => void composer.savePrompt(draft).catch((error: unknown) => pushErrorToast(String(error))),
      });
    }
    if (saved.length > 0) {
      items.push({
        label: t("agents.promptRemoveSaved"),
        icon: Trash2,
        separated: !draft.trim(),
        // Opened right after this one closes, where it was.
        onClick: () => setTimeout(() => setMenu((held) => (held ? { ...held, items: savedMenu(true) } : held)), 0),
      });
    }
    return items;
  };

  const models = BAR_MODELS[cli];
  const mode = status?.permission_mode ?? "";
  // No hook reports a mode change, so after a click the mode shown is unknown until the agent's
  // next turn reports it: the label stops claiming one rather than show the old one.
  if (switchedFrom !== null && (status?.state === "running" || mode !== switchedFrom)) setSwitchedFrom(null);
  const modeLabel =
    switchedFrom !== null || !mode ? t("agents.barMode") : MODE_LABEL[mode] ? t(MODE_LABEL[mode]) : mode;

  return (
    <div className="shrink-0 border-t border-[var(--cf-border)] bg-[var(--cf-surface)]">
      <div className="flex h-7 items-center gap-0.5 px-1.5">
        {barActions(cli).map((action) =>
          action.id === "mode" ? (
            <Tooltip key={action.id} label={t("agents.barModeHint")}>
              <button
                type="button"
                onClick={() => {
                  setSwitchedFrom(mode);
                  write(action.input);
                }}
                className="flex h-6 items-center gap-1 rounded px-1.5 text-badge text-[var(--cf-text-muted)] hover:bg-overlay-hover"
              >
                <ShieldCheck size={12} aria-hidden />
                {modeLabel}
              </button>
            </Tooltip>
          ) : (
            <IconButton
              key={action.id}
              label={ACTION_LABEL[action.id]}
              icon={ACTION_ICON[action.id]}
              onClick={() => (action.id === "interrupt" ? write(action.input) : composer.submitText(key, action.input.replace(/\r$/, "")))}
            />
          ),
        )}
        {models && (
          <IconButton
            label="agents.barModel"
            icon={Cpu}
            onClick={(e) =>
              openMenu(
                e,
                models.map((model) => ({ label: model, icon: Cpu, onClick: () => write(modelInput(model)) })),
              )
            }
          />
        )}
        {cli === "claude" && <IconButton label="agents.conversations" icon={History} onClick={() => setConversations(true)} />}
        <IconButton label="agents.promptSaved" icon={Bookmark} onClick={(e) => openMenu(e, savedMenu(false))} />
        <span className="flex-1" />
        {status?.context && <ContextMeter context={status.context} />}
      </div>

      {(queue?.length ?? 0) > 0 && (
        <ul aria-label={t("agents.promptQueue")} className="flex flex-col gap-0.5 px-2 pb-1">
          {queue?.map((prompt, index) => (
            <li key={`${index}-${prompt.text}`} className="flex items-center gap-1.5 rounded bg-[var(--cf-surface-raised)] px-1.5 text-badge text-[var(--cf-text-muted)]">
              <Clock size={11} aria-hidden className="shrink-0" />
              <span className="min-w-0 flex-1 truncate">{prompt.text || t("agents.promptImagesOnly", { count: prompt.images.length })}</span>
              <IconButton label="agents.promptSendNow" icon={SendHorizontal} onClick={() => composer.sendQueuedNow(key, index)} />
              <IconButton label="agents.promptDrop" icon={X} onClick={() => composer.dropQueued(key, index)} />
            </li>
          ))}
        </ul>
      )}

      {(images?.length ?? 0) > 0 && (
        <div className="flex flex-wrap gap-1 px-2 pb-1">
          {images?.map((path, index) => (
            <span key={path} className="flex items-center gap-1 rounded bg-[var(--cf-surface-raised)] px-1.5 text-badge text-[var(--cf-text)]">
              <ImageIcon size={11} aria-hidden />
              {t("agents.promptImage", { n: index + 1 })}
              <IconButton label="agents.promptDropImage" icon={X} onClick={() => composer.removeImage(key, path)} />
            </span>
          ))}
        </div>
      )}

      <div className="relative px-2 pb-2">
        {offered.length > 0 && mention && (
          <ul
            role="listbox"
            aria-label={t("agents.promptFiles")}
            className="absolute bottom-full left-2 right-2 z-20 mb-1 max-h-56 overflow-auto rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface-raised)] p-1 shadow"
          >
            {offered.map((path, index) => (
              <li
                key={path}
                role="option"
                aria-selected={index === mention.index}
                onMouseDown={(e) => {
                  e.preventDefault();
                  accept(path);
                }}
                className={`flex cursor-pointer items-center gap-1.5 truncate rounded px-1.5 py-0.5 text-ui ${
                  index === mention.index ? "bg-[var(--cf-accent-soft)] text-[var(--cf-text)]" : "text-[var(--cf-text-muted)]"
                }`}
              >
                <FileTypeIcon path={path} />
                <span className="truncate">{path}</span>
              </li>
            ))}
          </ul>
        )}
        <TextArea
          ref={areaRef}
          look="compact"
          value={draft}
          rows={Math.min(8, Math.max(1, draft.split("\n").length))}
          aria-label={t("agents.promptLabel", { title: session.title })}
          placeholder={t(linked ? "agents.promptPlaceholderLinked" : "agents.promptPlaceholder")}
          onChange={(e) => {
            composer.setDraft(key, e.target.value);
            setRecall(-1);
            watchMention(e.target.value, e.target.selectionStart);
          }}
          onKeyDown={onKeyDown}
          onPaste={onPaste}
          onBlur={() => setMention(null)}
          className="w-full resize-none font-sans"
        />
      </div>

      {menu && <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={() => setMenu(null)} />}
      {conversations && <ConversationsDialog session={session} onClose={() => setConversations(false)} />}
    </div>
  );
}

/** How full the conversation is: a short bar and its percentage, the counts in the tooltip (AGT-049). */
function ContextMeter({ context }: { context: AgentContextUsage }) {
  const t = useT();
  const level = contextLevel(context);
  const color = level === "high" ? "var(--cf-danger)" : level === "warn" ? "var(--cf-warning)" : "var(--cf-accent)";
  const label = t(level === "ok" ? "agents.contextHint" : "agents.contextHintCompact", {
    used: tokens(context.used),
    window: tokens(context.window),
    percent: Math.round(context.percent),
    model: context.model,
  });
  return (
    <Tooltip label={label}>
      <span role="meter" aria-label={label} aria-valuenow={Math.round(context.percent)} aria-valuemin={0} aria-valuemax={100} className="flex items-center gap-1 px-1 text-badge text-[var(--cf-text-muted)]">
        <span className="h-1.5 w-12 overflow-hidden rounded-full bg-[var(--cf-border)]">
          <span className="block h-full rounded-full" style={{ width: `${Math.min(100, context.percent)}%`, background: color }} />
        </span>
        {Math.round(context.percent)}%
      </span>
    </Tooltip>
  );
}
