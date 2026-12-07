import { describe, expect, it } from "vitest";
import { answersMessage, answerText, parseAsk, questionsOf, recommendedIndex, unanswered, UNANSWERED, type QuestionAnswer } from "./taskQuestions";
import { draftTask } from "./tasks";
import type { AgentTask, AgentTaskQuestion } from "../../types/domain";

const format: AgentTaskQuestion = { question: "CSV or XLSX?", options: ["CSV", "XLSX"], recommended: "CSV: nothing else reads XLSX" };
const who: AgentTaskQuestion = { question: " Who may export? ", options: [], recommended: "" };

const progress = (fields: Partial<NonNullable<AgentTask["progress"]>>): AgentTask["progress"] => ({
  step: "plan", step_index: 1, steps: 2, attempt: 1, dispatches: 1, state: "halted", note: "", resume_at: null, updated: [],
  asks: 1, questions: [format, who], review: null, awaiting: "", approve_plan: false, provider: "", model: "", effort: "",
  ...fields,
});

describe("what a step asked (TASK-041)", () => {
  it("is there to answer only while the pipeline is halted on it", () => {
    const task = (fields: Partial<NonNullable<AgentTask["progress"]>>) => ({ ...draftTask("w1", "p1"), progress: progress(fields) });
    expect(questionsOf(task({}))).toEqual([format, who]);
    expect(questionsOf(task({ state: "running" }))).toEqual([]);
    expect(questionsOf({ progress: null })).toEqual([]);
  });

  it("reads a turn's answer as its questions, and anything else as no questions", () => {
    const asked = JSON.stringify({ signal: "ask", questions: [format, { question: "Who may export?" }, { question: "  " }, "not one"] });
    expect(parseAsk(` ${asked}\n`)).toEqual([format, { question: "Who may export?", options: [], recommended: "" }]);
    expect(parseAsk('{"signal":"ask","questions":[]}')).toBeNull();
    expect(parseAsk('{"signal":"object","claim":"x"}')).toBeNull();
    expect(parseAsk('{"verdict":"ok"}')).toBeNull();
    expect(parseAsk("## Plan\n\n1. Add the export.")).toBeNull();
    expect(parseAsk("{not json")).toBeNull();
  });

  it("marks the choice the step's recommendation begins with", () => {
    expect(recommendedIndex(format)).toBe(0);
    expect(recommendedIndex({ ...format, recommended: "xlsx, for the formulas" })).toBe(1);
    expect(recommendedIndex({ ...format, recommended: "Neither: ask the client" })).toBe(-1);
    expect(recommendedIndex(who)).toBe(-1);
    // Two choices that begin alike: the longer one is the one that was meant.
    expect(recommendedIndex({ question: "Format?", options: ["CSV", "CSV and JSON"], recommended: "CSV and JSON — both are read" })).toBe(1);
  });
});

describe("answering by choosing", () => {
  const chosen: QuestionAnswer[] = [{ kind: "option", index: 1 }, { kind: "other", text: "  Admins only " }];

  it("takes a choice as it was offered and the person's words trimmed", () => {
    expect(answerText(format, chosen[0] ?? UNANSWERED)).toBe("XLSX");
    expect(answerText(who, chosen[1] ?? UNANSWERED)).toBe("Admins only");
    expect(answerText(format, UNANSWERED)).toBe("");
    expect(answerText(format, { kind: "option", index: 7 })).toBe("");
  });

  it("counts what is left to answer, blank words included", () => {
    expect(unanswered([format, who], [])).toBe(2);
    expect(unanswered([format, who], [chosen[0] ?? UNANSWERED, { kind: "other", text: "   " }])).toBe(1);
    expect(unanswered([format, who], chosen)).toBe(0);
  });

  it("tells the step each question as it asked it, with the answer under it", () => {
    expect(answersMessage([format, who], chosen)).toBe(
      ["My answers to your questions:", "1. CSV or XLSX?", "   Answer: XLSX", "2. Who may export?", "   Answer: Admins only"].join("\n"),
    );
  });

  it("adds what the person wrote besides, and leaves an unanswered one to the step", () => {
    expect(answersMessage([format], [UNANSWERED], " Keep it small. ")).toBe(
      ["My answers to your questions:", "1. CSV or XLSX?", "   Answer: decide it yourself, as you recommended", "", "Keep it small."].join("\n"),
    );
  });
});
