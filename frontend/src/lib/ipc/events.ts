import { listen } from "../bridge/host";
// Re-exported so components can type an unsubscribe handle without reaching into lib/bridge.
export type { UnlistenFn } from "../bridge/host";
import type { AgentTask, CodemapProgressEvent, GitDoneEvent, GitProgressEvent, TerminalStatus } from "../../types/domain";
import type {
  StreamMessage as ApiStreamMessage,
  StreamStatusEvent as ApiStreamStatusEvent,
} from "../../types/api";
import type { StackFrame } from "./commands";

export const onGitProgress = (handler: (event: GitProgressEvent) => void) =>
  listen<GitProgressEvent>("git:progress", (e) => handler(e.payload));

export const onGitDone = (handler: (event: GitDoneEvent) => void) =>
  listen<GitDoneEvent>("git:done", (e) => handler(e.payload));

export interface TerminalOutputEvent {
  id: string;
  data: string;
  /** Where `data` starts in the session's whole output (AGT-002): an event behind a snapshot's
   * `end` is already in that snapshot. */
  offset: number;
}

export const onTerminalOutput = (handler: (event: TerminalOutputEvent) => void) =>
  listen<TerminalOutputEvent>("terminal:output", (e) => handler(e.payload));

export const onTerminalExit = (handler: (event: { id: string }) => void) =>
  listen<{ id: string }>("terminal:exit", (e) => handler(e.payload));

/** A session's state changed — published on transitions only, never per chunk (AGT-004). */
export const onTerminalState = (handler: (event: TerminalStatus) => void) =>
  listen<TerminalStatus>("terminal:state", (e) => handler(e.payload));

/** A task whose stored half changed without the renderer asking: an unattended turn began or ended (TASK-005). */
export const onAgentTaskChanged = (handler: (task: AgentTask) => void) =>
  listen<AgentTask>("agent-task:changed", (e) => handler(e.payload));

export const onRepoFsChanged =(handler: (event: { repo_path: string }) => void) =>
  listen<{ repo_path: string }>("repo:fs-changed", (e) => handler(e.payload));

export const onSkillsProgress = (handler: (event: { line: string }) => void) =>
  listen<{ line: string }>("skills:progress", (e) => handler(e.payload));

export interface AiOutputEvent {
  run_id: string;
  stream: "stdout" | "stderr";
  line: string;
}

/** One line of a running AI process's output, as it happens. */
export const onAiOutput = (handler: (event: AiOutputEvent) => void) =>
  listen<AiOutputEvent>("ai:output", (e) => handler(e.payload));

export interface DebugPausedEvent {
  /** `breakpoint`, `step`, `exception`… */
  reason: string;
  frames: StackFrame[];
}

/** The program stopped: at a breakpoint, after a step, or on an exception. */
export const onDebugPaused = (handler: (event: DebugPausedEvent) => void) =>
  listen<DebugPausedEvent>("debug:paused", (e) => handler(e.payload));

export const onDebugResumed = (handler: () => void) => listen("debug:resumed", () => handler());

/** A line the debugged program printed, or a `console.*` call it made. */
export const onDebugOutput = (handler: (event: { kind: string; text: string }) => void) =>
  listen<{ kind: string; text: string }>("debug:output", (e) => handler(e.payload));

export const onDebugTerminated = (handler: () => void) => listen("debug:terminated", () => handler());

/** One frame of a live WebSocket/Socket.IO/MQTT connection. Routed by `connection_id`, not by
 * tab: the transport has no idea which tab opened the socket. */
export const onApiStreamMessage = (handler: (event: ApiStreamMessage) => void) =>
  listen<ApiStreamMessage>("api:stream-message", (e) => handler(e.payload));

export const onApiStreamStatus = (handler: (event: ApiStreamStatusEvent) => void) =>
  listen<ApiStreamStatusEvent>("api:stream-status", (e) => handler(e.payload));

/** The stage a code map build is in (CODEMAP-002). Routed by `root_path`, exactly as it was sent. */
export const onCodemapProgress = (handler: (event: CodemapProgressEvent) => void) =>
  listen<CodemapProgressEvent>("codemap:progress", (e) => handler(e.payload));

export interface SidecarStatusEvent {
  status: "starting" | "ready" | "down";
  detail?: string;
}

/**
 * Whether the .NET core is answering.
 *
 * The shell has emitted this since the sidecar became a separate process and nothing listened to it,
 * which is how a core that failed to start looked like an app whose buttons did nothing. Pair it with
 * `host.sidecarStatus()` rather than using it alone: a core that never spawns is `down` before this
 * window has attached a handler, so the event on its own can only report a late failure.
 */
export const onSidecarStatus = (handler: (event: SidecarStatusEvent) => void) =>
  listen<SidecarStatusEvent>("codeflow:sidecar-status", (e) => handler(e.payload));
