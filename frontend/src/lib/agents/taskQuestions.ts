import type { AgentTask, AgentTaskQuestion } from "../../types/domain";

/**
 * How one question stands while the person answers it (TASK-041): a choice of the step's own, or
 * words of theirs. Writing in the box is choosing it, so the two are never both the answer.
 */
export type QuestionAnswer = { kind: "none" } | { kind: "option"; index: number } | { kind: "other"; text: string };

export const UNANSWERED: QuestionAnswer = { kind: "none" };

/** What a halted task's step asked, or none: a task that waits for something else has no questions. */
export const questionsOf = (task: Pick<AgentTask, "progress">): readonly AgentTaskQuestion[] =>
  task.progress?.state === "halted" ? task.progress.questions : [];

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === "object" && value !== null && !Array.isArray(value);

/**
 * A turn's answer as the questions it asked (TASK-022's signal), or null when it is not that. Read
 * for the Journey, where such a turn is shown as its questions and not as the JSON it wrote; what
 * is answered is `progress.questions`, which Go read. An answer Go understood and this does not —
 * one inside a fence, say — is shown as it came.
 */
export function parseAsk(text: string): AgentTaskQuestion[] | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith("{")) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    return null;
  }
  if (!isRecord(parsed) || parsed.signal !== "ask" || !Array.isArray(parsed.questions)) return null;
  const questions = parsed.questions.flatMap((item: unknown): AgentTaskQuestion[] => {
    if (!isRecord(item) || typeof item.question !== "string" || item.question.trim() === "") return [];
    const options = Array.isArray(item.options) ? item.options.filter((option): option is string => typeof option === "string") : [];
    return [{ question: item.question, options, recommended: typeof item.recommended === "string" ? item.recommended : "" }];
  });
  return questions.length > 0 ? questions : null;
}

/** The answer as the step is told it; "" while there is none. */
export function answerText(question: AgentTaskQuestion, answer: QuestionAnswer): string {
  if (answer.kind === "option") return question.options[answer.index] ?? "";
  if (answer.kind === "other") return answer.text.trim();
  return "";
}

/** How many of the questions have no answer yet. */
export const unanswered = (questions: readonly AgentTaskQuestion[], answers: readonly QuestionAnswer[]): number =>
  questions.filter((question, at) => answerText(question, answers[at] ?? UNANSWERED) === "").length;

/**
 * The choice the step recommended, by its place among the choices, or -1. The step writes "the
 * choice you would take, and why in a line", so the choice is what that line begins with — the
 * longest such choice, for two that share a beginning ("CSV", "CSV and JSON").
 */
export function recommendedIndex(question: AgentTaskQuestion): number {
  const said = question.recommended.trim().toLowerCase();
  if (said === "") return -1;
  let found = -1;
  question.options.forEach((option, at) => {
    const choice = option.trim().toLowerCase();
    if (choice === "" || !said.startsWith(choice)) return;
    if (found < 0 || choice.length > (question.options[found] ?? "").trim().length) found = at;
  });
  return found;
}

/**
 * What the step is told when the person answers (TASK-022): each question as it asked it, with the
 * answer under it, then anything they added. In English, as everything a step is told is; the
 * answers themselves are the person's words.
 */
export function answersMessage(questions: readonly AgentTaskQuestion[], answers: readonly QuestionAnswer[], note = ""): string {
  const lines = questions.flatMap((question, at) => {
    const answer = answerText(question, answers[at] ?? UNANSWERED);
    return [`${at + 1}. ${question.question.trim()}`, `   Answer: ${answer === "" ? "decide it yourself, as you recommended" : answer}`];
  });
  const added = note.trim();
  return ["My answers to your questions:", ...lines, ...(added === "" ? [] : ["", added])].join("\n");
}
