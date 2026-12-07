import { useState } from "react";
import { CornerDownLeft } from "lucide-react";
import { Button } from "../common/Button";
import { useT } from "../../state/languageStore";
import { answersMessage, recommendedIndex, unanswered, UNANSWERED, type QuestionAnswer } from "../../lib/agents/taskQuestions";
import type { AgentTaskQuestion } from "../../types/domain";

const FIELD =
  "w-full rounded-md border border-[var(--cf-border)] bg-[var(--cf-surface)] px-2 py-1.5 text-ui text-[var(--cf-text)] outline-none focus:border-[var(--cf-accent)]";

/**
 * What a step asked, answered by choosing (TASK-041): each question with its choices — the one the
 * step recommends marked — and a box for an answer in the person's own words. What is sent is the
 * message the step would have been written by hand (TASK-022), so nothing changes for the step.
 */
export function TaskQuestions({
  questions,
  pending,
  onAnswer,
}: {
  questions: readonly AgentTaskQuestion[];
  /** The answer is on its way: nothing can be changed. */
  pending: boolean;
  onAnswer: (message: string) => void;
}) {
  const t = useT();
  const [answers, setAnswers] = useState<QuestionAnswer[]>(() => questions.map(() => UNANSWERED));
  const [note, setNote] = useState("");
  const answer = (at: number, next: QuestionAnswer) => setAnswers((held) => questions.map((_, i) => (i === at ? next : (held[i] ?? UNANSWERED))));
  const left = unanswered(questions, answers);

  return (
    <fieldset className="flex flex-col gap-3 rounded-md border border-[var(--cf-accent)] p-3" disabled={pending}>
      <legend className="px-1 text-badge text-[var(--cf-text-muted)]">{t("tasks.questions.title")}</legend>
      <p className="text-badge text-[var(--cf-text-muted)]">{t("tasks.questions.hint")}</p>

      {questions.map((question, at) => {
        const held = answers[at] ?? UNANSWERED;
        const recommended = recommendedIndex(question);
        return (
          <section key={`${at}:${question.question}`} className="flex flex-col gap-1.5">
            <h3 id={`task-question-${at}`} className="text-ui font-medium break-words">
              {at + 1}. {question.question}
            </h3>
            {question.options.length > 0 && (
              <div role="radiogroup" aria-labelledby={`task-question-${at}`} className="flex flex-col gap-1">
                {question.options.map((option, index) => {
                  const chosen = held.kind === "option" && held.index === index;
                  return (
                    <button
                      // The step's own list: a choice has no id but its place in it.
                      key={`${index}:${option}`}
                      type="button"
                      role="radio"
                      aria-checked={chosen}
                      onClick={() => answer(at, { kind: "option", index })}
                      className="flex items-center gap-2 rounded-md border px-2 py-1.5 text-left text-ui hover:bg-overlay-hover"
                      style={{ borderColor: chosen ? "var(--cf-accent)" : "var(--cf-border)" }}
                    >
                      <span
                        aria-hidden
                        className="h-3 w-3 shrink-0 rounded-full border"
                        style={{ borderColor: chosen ? "var(--cf-accent)" : "var(--cf-text-muted)", background: chosen ? "var(--cf-accent)" : "transparent" }}
                      />
                      <span className="min-w-0 flex-1 break-words">{option}</span>
                      {index === recommended && <span className="shrink-0 text-badge text-[var(--cf-success)]">{t("tasks.questions.recommended")}</span>}
                    </button>
                  );
                })}
              </div>
            )}
            {/* The step's reason for its choice, or its whole recommendation when it is none of the choices. */}
            {question.recommended.trim() !== "" && (
              <p className="text-badge break-words text-[var(--cf-text-muted)]">{t("tasks.questions.recommends", { what: question.recommended.trim() })}</p>
            )}
            <input
              type="text"
              value={held.kind === "other" ? held.text : ""}
              onChange={(e) => answer(at, e.target.value === "" ? UNANSWERED : { kind: "other", text: e.target.value })}
              aria-label={t("tasks.questions.other", { n: at + 1 })}
              placeholder={t(question.options.length > 0 ? "tasks.questions.otherPlaceholder" : "tasks.questions.answerPlaceholder")}
              className={FIELD}
            />
          </section>
        );
      })}

      <textarea
        value={note}
        onChange={(e) => setNote(e.target.value)}
        rows={2}
        aria-label={t("tasks.questions.note")}
        placeholder={t("tasks.questions.notePlaceholder")}
        className={`${FIELD} resize-y`}
      />
      <div className="flex items-center gap-2">
        <span role="status" className="min-w-0 flex-1 text-badge text-[var(--cf-text-muted)]">
          {left > 0 ? t("tasks.questions.left", { n: left }) : ""}
        </span>
        <Button
          size="sm"
          variant="primary"
          icon={CornerDownLeft}
          pending={pending}
          disabled={left > 0}
          onClick={() => onAnswer(answersMessage(questions, answers, note))}
        >
          {t("tasks.questions.send")}
        </Button>
      </div>
    </fieldset>
  );
}
