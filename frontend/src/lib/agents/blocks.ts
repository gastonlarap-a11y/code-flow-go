import type { IDisposable, IMarker, Terminal } from "@xterm/xterm";

/**
 * Warp-style command blocks over a plain xterm (AGT-016).
 *
 * The shell integration (AGT-005) marks each prompt (`OSC 133;A`), command start (`;C`) and end
 * (`;D;<code>`), and names the command line (`OSC 633;E`). Each mark becomes an xterm marker, so a
 * block keeps its place as the buffer scrolls; a finished block gets a strip in the margin — green
 * for exit 0, red otherwise — and can be jumped to, selected and copied.
 *
 * What it cannot do is fold a block away: xterm has no way to hide lines of its buffer. The strip,
 * the jump and the copy are what is left of Warp's blocks without that, and they are the parts that
 * matter when scrolling back through an agent's run.
 */
export interface CommandBlock {
  /** The prompt line, where the block starts. */
  prompt: IMarker;
  /** Where the command's output starts; absent when the shell has no command-start mark. */
  output?: IMarker;
  /** Set once the command finished. */
  end?: IMarker;
  command: string;
  exitCode: number | null;
}

export interface Blocks extends IDisposable {
  list: () => readonly CommandBlock[];
  /** Scrolls to the previous (-1) or next (+1) block from the top of the viewport. */
  jump: (direction: -1 | 1) => void;
  /** The finished block at a buffer line, if any. */
  at: (line: number) => CommandBlock | undefined;
  /** A block's output as text — what "copy output" copies. */
  outputOf: (block: CommandBlock) => string;
}

/** How many blocks are kept; older ones lose their markers as the scrollback drops their lines. */
const MAX_BLOCKS = 500;

/** Reverses the escaping the integration applies to `OSC 633;E` (backslash, `;` and control bytes as `\xHH`). */
export function unescapeCommand(value: string): string {
  return value.replace(/\\(\\|x([0-9a-fA-F]{2}))/g, (_, escaped: string, hex: string | undefined) =>
    hex ? String.fromCharCode(Number.parseInt(hex, 16)) : escaped,
  );
}

/** Rows a block's strip spans: from its prompt to the line before its end mark, at least one. */
export function blockHeight(promptLine: number, endLine: number): number {
  return Math.max(1, endLine - promptLine);
}

export function attachBlocks(term: Terminal, colors: { ok: string; failed: string }): Blocks {
  const blocks: CommandBlock[] = [];
  let pendingCommand = "";
  const disposables: IDisposable[] = [];

  const current = () => blocks[blocks.length - 1];

  const decorate = (block: CommandBlock) => {
    // The whole block, prompt to last line of output: D arrives at the start of the line after it.
    const decoration = term.registerDecoration({
      marker: block.prompt,
      x: 0,
      width: 1,
      height: blockHeight(block.prompt.line, block.end?.line ?? block.prompt.line),
      layer: "top",
      overviewRulerOptions: { color: block.exitCode === 0 ? colors.ok : colors.failed, position: "left" },
    });
    decoration?.onRender((element) => {
      element.classList.add("cf-block-strip");
      element.style.background = "transparent";
      // 2px on the cell's left edge: wide enough to read, narrow enough not to cover the glyph.
      element.style.borderLeft = `2px solid ${block.exitCode === 0 ? colors.ok : colors.failed}`;
      element.style.pointerEvents = "none";
      element.title = block.command ? `${block.command} → ${block.exitCode ?? "?"}` : `→ ${block.exitCode ?? "?"}`;
    });
  };

  disposables.push(
    term.parser.registerOscHandler(133, (data) => {
      const [mark, param] = data.split(";");
      if (mark === "A") {
        const prompt = term.registerMarker(0);
        if (prompt) {
          blocks.push({ prompt, command: "", exitCode: null });
          if (blocks.length > MAX_BLOCKS) blocks.shift()?.prompt.dispose();
        }
      } else if (mark === "C") {
        const block = current();
        if (block && !block.output) {
          block.output = term.registerMarker(0);
          block.command = pendingCommand;
        }
        pendingCommand = "";
      } else if (mark === "D") {
        const block = current();
        if (block && !block.end) {
          block.end = term.registerMarker(0);
          const code = Number.parseInt(param ?? "", 10);
          block.exitCode = Number.isNaN(code) ? null : code;
          if (block.output) decorate(block); // a prompt that ran nothing is not a block
        }
      }
      return true; // handled: nothing else needs to see it
    }),
    term.parser.registerOscHandler(633, (data) => {
      if (data.startsWith("E;")) pendingCommand = unescapeCommand(data.slice(2));
      return true;
    }),
  );

  const finished = () => blocks.filter((b) => b.output && b.end && !b.prompt.isDisposed);

  return {
    list: finished,
    jump: (direction) => {
      const top = term.buffer.active.viewportY;
      const lines = finished().map((b) => b.prompt.line);
      const target = direction < 0 ? lines.filter((l) => l < top).pop() : lines.find((l) => l > top);
      if (target !== undefined) term.scrollToLine(target);
    },
    at: (line) => finished().find((b) => b.prompt.line <= line && (b.end?.line ?? Infinity) >= line),
    outputOf: (block) => {
      if (!block.output || !block.end) return "";
      const buffer = term.buffer.active;
      const out: string[] = [];
      for (let y = block.output.line; y < block.end.line; y++) {
        const line = buffer.getLine(y);
        if (line) out.push(line.translateToString(true));
      }
      return out.join("\n").trimEnd();
    },
    dispose: () => {
      for (const d of disposables) d.dispose();
      for (const block of blocks) {
        block.prompt.dispose();
        block.output?.dispose();
        block.end?.dispose();
      }
      blocks.length = 0;
    },
  };
}
