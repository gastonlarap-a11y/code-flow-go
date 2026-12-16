import { useEffect, useRef, useState } from "react";
import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import { WebglAddon } from "@xterm/addon-webgl";
import "@xterm/xterm/css/xterm.css";
import { Bot, ChevronDown, ChevronUp, Copy, Wrench, X } from "lucide-react";
import { resizeTerminal, terminalAck, terminalSnapshot } from "../../lib/ipc/commands";
import { createAcker } from "../../lib/agents/ack";
import { createRefitter } from "../../lib/agents/refit";
import { onTerminalOutput, type TerminalOutputEvent } from "../../lib/ipc/events";
import { attachBlocks, type Blocks, type CommandBlock } from "../../lib/agents/blocks";
import { composerCli, fenced, outputTail } from "../../lib/agents/composer";
import { sendToAgent } from "../../state/agentComposerStore";
import { ContextMenu, type MenuItem } from "../common/ContextMenu";
import { terminalTheme } from "../../lib/agents/terminalTheme";
import { useLatestRef } from "../../lib/ui/useLatestRef";
import { copyText } from "../../lib/ui/useCopy";
import { useThemeStore } from "../../state/themeStore";
import { useAgentsStore } from "../../state/agentsStore";
import { useT } from "../../state/languageStore";
import { IconButton } from "../common/IconButton";

const isMac = typeof navigator !== "undefined" && /Mac/.test(navigator.platform);

/**
 * One console of the agents view, attached to a live Go session (AGT-002, AGT-015, AGT-016).
 *
 * Mounted only while it is on screen. On mount it subscribes to the session's output first and asks
 * for its snapshot second; output that arrives in between is held, and on the snapshot's arrival
 * anything already in it — `offset` below the snapshot's `end` — is dropped. Nothing is lost and
 * nothing is printed twice, and a hidden console costs Go's buffer, not an xterm.
 */
export function AgentTerminal({
  agentKey,
  sessionId,
  focused,
  webgl,
}: {
  agentKey: string;
  sessionId: string;
  focused: boolean;
  /** Draw with WebGL; read once, when the terminal is created. */
  webgl: boolean;
}) {
  const t = useT();
  const resolvedTheme = useThemeStore((s) => s.resolved);
  const containerRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const searchRef = useRef<SearchAddon | null>(null);
  const blocksRef = useRef<Blocks | null>(null);
  const [searching, setSearching] = useState(false);
  const [query, setQuery] = useState("");
  const focusedRef = useLatestRef(focused);
  // Read at creation only: switching renderer under a live terminal would rebuild it for nothing.
  const webglRef = useLatestRef(webgl);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return;
    let disposed = false;
    let unlisten: (() => void) | undefined;

    const theme = terminalTheme();
    const term = new Terminal({
      fontSize: 13,
      // Nerd Fonts first, when installed: agents and prompt themes (Powerlevel10k, Starship) print
      // their glyphs, which every other font draws as empty boxes.
      fontFamily:
        '"MesloLGS NF", "JetBrainsMono Nerd Font", "Hack Nerd Font", "FiraCode Nerd Font", ui-monospace, Menlo, Consolas, monospace',
      theme,
      cursorBlink: true,
      scrollback: 10_000,
      // `unicode.activeVersion` and decorations are proposed API in xterm 6.
      allowProposedApi: true,
    });
    const fit = new FitAddon();
    const search = new SearchAddon();
    term.loadAddon(fit);
    term.loadAddon(search);
    term.loadAddon(new Unicode11Addon());
    term.unicode.activeVersion = "11";
    term.open(container);

    // The GPU renderer for the first consoles on screen only (WEBGL_PANE_LIMIT): past the browser's
    // cap of live contexts the oldest are lost, which are the first consoles of the grid. A context
    // lost anyway falls back to the DOM renderer rather than leaving the pane blank.
    if (webglRef.current) {
      try {
        const gpu = new WebglAddon();
        gpu.onContextLoss(() => gpu.dispose());
        term.loadAddon(gpu);
      } catch {
        // No WebGL2 here: the DOM renderer xterm started with stays.
      }
    }

    const blocks = attachBlocks(term, { ok: theme.green ?? "#30a46c", failed: theme.red ?? "#e5484d" });
    termRef.current = term;
    searchRef.current = search;
    blocksRef.current = blocks;
    fit.fit();

    term.attachCustomKeyEventHandler((event) => {
      if (event.type !== "keydown") return true;
      const mod = isMac ? event.metaKey : event.ctrlKey && event.shiftKey;
      if (mod && (event.key === "ArrowUp" || event.key === "ArrowDown")) {
        blocks.jump(event.key === "ArrowUp" ? -1 : 1);
        return false;
      }
      if (mod && event.key.toLowerCase() === "f") {
        setSearching(true);
        return false;
      }
      return true;
    });

    const input = term.onData((data) => useAgentsStore.getState().write(agentKey, data));

    // Flow control (AGT-007): each batch is acknowledged once xterm has parsed it, so Go stops
    // reading a flooding session while this pane is behind instead of queueing without bound.
    // Nothing is acknowledged once the pane is gone: an ack after the unmount's -1 would turn flow
    // control back on for a session nobody draws (Go's ackStall recovers from one that slips past).
    const ack = createAcker((offset) => (disposed ? Promise.resolve() : terminalAck(sessionId, offset)));
    // Fits wait for the replay and then reach the PTY once per frame, and only when the size changed.
    const refitter = createRefitter({
      fit: () => {
        if (container.clientWidth === 0 || container.clientHeight === 0) return null;
        fit.fit();
        return { cols: term.cols, rows: term.rows };
      },
      send: ({ cols, rows }) => void resizeTerminal(sessionId, cols, rows).catch(() => {}),
    });
    const draw = (event: TerminalOutputEvent) => {
      if (disposed) return;
      term.write(event.data, () => ack(event.offset));
    };

    void (async () => {
      let end = -1;
      const held: TerminalOutputEvent[] = [];
      unlisten = await onTerminalOutput((event) => {
        if (event.id !== sessionId) return;
        if (end < 0) held.push(event);
        else if (event.offset >= end) draw(event);
      });
      if (disposed) {
        unlisten();
        return;
      }
      const snapshot = await terminalSnapshot(sessionId).catch(() => ({ data: "", end: 0, cols: 0, rows: 0 }));
      if (disposed) return;
      // Replayed at the size it was laid out for, then fitted: xterm reflows what it wrapped, where
      // replaying at the pane's width would break every full-width line the shell drew (AGT-002).
      if (snapshot.cols > 0 && snapshot.rows > 0) term.resize(snapshot.cols, snapshot.rows);
      term.write(snapshot.data);
      end = snapshot.end;
      for (const event of held) if (event.offset >= end) draw(event);
      // After the replay is parsed: fitting before would reflow an empty buffer. Acknowledging the
      // snapshot's end is also what turns flow control on for this session.
      term.write("", () => {
        if (disposed) return;
        ack(end);
        refitter.ready();
      });
      if (focusedRef.current) term.focus();
    })();

    const observer = new ResizeObserver(() => refitter.schedule());
    observer.observe(container);

    return () => {
      disposed = true;
      observer.disconnect();
      refitter.dispose();
      input.dispose();
      unlisten?.();
      // Nobody draws this session now: Go must not wait for a pane that is gone.
      void terminalAck(sessionId, -1).catch(() => {});
      blocks.dispose();
      term.dispose();
      termRef.current = null;
      searchRef.current = null;
      blocksRef.current = null;
    };
    // The pane is rebuilt for a new session; every other input is read through refs.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sessionId, agentKey]);

  useEffect(() => {
    if (termRef.current) termRef.current.options.theme = terminalTheme();
  }, [resolvedTheme]);

  useEffect(() => {
    if (focused) termRef.current?.focus();
  }, [focused]);

  const find = (direction: 1 | -1) => {
    const search = searchRef.current;
    if (!search || !query) return;
    if (direction > 0) search.findNext(query);
    else search.findPrevious(query);
  };

  const closeSearch = () => {
    setSearching(false);
    // A new search starts empty, the way a browser's find bar does not but every terminal's does.
    setQuery("");
    searchRef.current?.clearDecorations();
    termRef.current?.focus();
  };

  /** The block under a viewport y coordinate, or the last one. */
  const blockAt = (clientY: number): CommandBlock | undefined => {
    const term = termRef.current;
    const blocks = blocksRef.current;
    const container = containerRef.current;
    if (!term || !blocks || !container) return undefined;
    const rect = container.getBoundingClientRect();
    const row = Math.floor(((clientY - rect.top) / Math.max(rect.height, 1)) * term.rows);
    const line = term.buffer.active.viewportY + Math.max(0, Math.min(term.rows - 1, row));
    return blocks.at(line) ?? blocks.list().at(-1);
  };

  // A command of a shell console can go to an agent (AGT-055): its output, or — when it failed —
  // a request to fix it. Not from an agent's own console, where the block is the agent itself.
  const command = useAgentsStore((s) => s.sessions.find((session) => session.key === agentKey)?.command ?? "");
  const [menu, setMenu] = useState<{ x: number; y: number; block: CommandBlock; output: string } | null>(null);
  const menuItems = (block: CommandBlock, output: string): MenuItem[] => {
    const items: MenuItem[] = [{ label: t("agents.copyOutput"), icon: Copy, onClick: () => void copyText(output) }];
    if (composerCli(command)) return items;
    const shown = `$ ${block.command}\n${outputTail(output)}`;
    if (block.exitCode !== null && block.exitCode !== 0) {
      items.push({
        label: t("agents.askToFix"),
        icon: Wrench,
        separated: true,
        onClick: () => {
          sendToAgent(`${t("agents.fixPrompt", { command: block.command, code: block.exitCode ?? 1 })}\n\n${fenced(shown)}`, { submit: true });
        },
      });
    }
    items.push({
      label: t("agents.sendOutput"),
      icon: Bot,
      separated: block.exitCode === null || block.exitCode === 0,
      onClick: () => {
        sendToAgent(fenced(shown));
      },
    });
    return items;
  };

  return (
    <div className="relative flex h-full min-h-0 w-full flex-col">
      {searching && (
        <div className="absolute right-2 top-2 z-10 flex items-center gap-1 rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface-raised)] p-1 shadow">
          <input
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") find(e.shiftKey ? -1 : 1);
              else if (e.key === "Escape") closeSearch();
            }}
            aria-label={t("agents.search")}
            placeholder={t("agents.search")}
            className="w-40 rounded-sm bg-transparent px-1 text-ui text-[var(--cf-text)] outline-none"
          />
          <IconButton label="agents.searchPrev" icon={ChevronUp} onClick={() => find(-1)} />
          <IconButton label="agents.searchNext" icon={ChevronDown} onClick={() => find(1)} />
          <IconButton label="agents.searchClose" icon={X} onClick={closeSearch} />
        </div>
      )}
      <div
        ref={containerRef}
        onContextMenu={(e) => {
          // Right-click opens the block under the pointer's line: copy its output, or hand it to an
          // agent — the Warp gestures a plain terminal has no other way to offer.
          e.preventDefault();
          const block = blockAt(e.clientY);
          if (block) setMenu({ x: e.clientX, y: e.clientY, block, output: blocksRef.current?.outputOf(block) ?? "" });
        }}
        className="min-h-0 flex-1 overflow-hidden p-1.5"
      />
      {menu && <ContextMenu x={menu.x} y={menu.y} items={menuItems(menu.block, menu.output)} onClose={() => setMenu(null)} />}
    </div>
  );
}
