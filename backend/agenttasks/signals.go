package agenttasks

import (
	"fmt"
	"strings"
)

// A step that answers in prose may, when its pipeline lets it, answer with a signal instead: a
// question for the person (TASK-022) or an objection to an earlier step (TASK-023). Both are opt-in
// per step — a pipeline that says nothing runs as it always did, deciding by itself.

const (
	// SignalAsk stops the pipeline for the person to answer; SignalObject sends an earlier step's
	// answer back to its author.
	SignalAsk    = "ask"
	SignalObject = "object"

	// maxAsks is how many times one step may stop to ask before it has to decide (TASK-022): each
	// is a person's attention, and a step that keeps asking is one that will not start.
	maxAsks = 3
	// maxObjectionRounds is how many times one step may object to the same earlier step in one run
	// (TASK-023). Past it the two will not agree, and a third turn each would only say it again.
	maxObjectionRounds = 2
	// maxObjectionAnswer bounds how much of an objected step's answer is kept to show the person.
	maxObjectionAnswer = 4000
)

// AskShape and ObjectShape are the signals as a step is shown them.
const (
	AskShape    = `{"signal": "ask", "questions": [{"question": "what you need decided", "options": ["one choice", "another choice"], "recommended": "the choice you would take, and why in a line"}]}`
	ObjectShape = `{"signal": "object", "claim": "what in the earlier step's answer cannot be done as written", "evidence": "the file and line, the command's output or the error that shows it"}`
)

// Question is one thing a step needs the person to decide.
type Question struct {
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Recommended string   `json:"recommended"`
}

// Signal is a step's answer when it is not its work: questions, or an objection.
type Signal struct {
	// Signal is SignalAsk or SignalObject.
	Signal    string     `json:"signal"`
	Questions []Question `json:"questions"`
	Claim     string     `json:"claim"`
	Evidence  string     `json:"evidence"`
}

// Objection is one step saying an earlier step's answer cannot be done as written, and what that
// step's author answered.
type Objection struct {
	From     string
	To       string
	Claim    string
	Evidence string
	// Answer is what the objected step said, "" until it has.
	Answer string
}

// parseSignal reads a step's answer as a signal. Anything else — prose, an object of another
// shape — is the step's ordinary answer. The outermost object is what is read, as for a verdict:
// an engine may wrap it in a fence.
func parseSignal(text string) (Signal, bool) {
	signal, found := readAnswer(text, func(signal Signal) bool {
		return signal.Signal == SignalAsk || signal.Signal == SignalObject
	})
	if !found {
		return Signal{}, false
	}
	switch signal.Signal {
	case SignalAsk:
		asked := signal.Questions[:0]
		for _, question := range signal.Questions {
			if strings.TrimSpace(question.Question) != "" {
				// A question with no choices is answered in words; its list is still a list
				// (TASK-041: the renderer maps over it).
				if question.Options == nil {
					question.Options = []string{}
				}
				asked = append(asked, question)
			}
		}
		if len(asked) == 0 {
			return Signal{}, false
		}
		signal.Questions = asked
		return signal, true
	case SignalObject:
		signal.Claim, signal.Evidence = strings.TrimSpace(signal.Claim), strings.TrimSpace(signal.Evidence)
		if signal.Claim == "" {
			return Signal{}, false
		}
		return signal, true
	default:
		return Signal{}, false
	}
}

// heeds reports whether a step of this kind may signal at all: the ones that answer in prose and
// work on the task. A review answers with a verdict, which is its own way of sending work back; a
// context step works in another folder, after everything is decided.
func (k StepKind) heeds() bool { return k == StepPlan || k == StepWork }

// signalsNote is the last paragraphs of a step's prompt that say which signals it may answer with.
// ask is whether the step may ask the person in this run (job.mayAsk); asks is how many times it
// has asked already.
func signalsNote(step Step, ask bool, asks int) string {
	var note strings.Builder
	if ask && asks < maxAsks {
		note.WriteString("\n\nFor this step a person can answer, which is an exception to working unattended. " +
			"If — and only if — you cannot do this properly without a decision that is theirs to make (the task is ambiguous " +
			"in a way the repository does not settle, or it needs something only they can allow), do not guess and do not go on: " +
			"answer with one JSON object and nothing else — no prose around it, no code fence — of exactly this shape:\n" + AskShape +
			"\nAsk everything at once, each question with the choices you see and the one you recommend. " +
			"What you can find out by reading, find out instead of asking. Otherwise answer as usual.")
	}
	if step.ObjectTo != "" {
		fmt.Fprintf(&note, "\n\nIf what step %q answered cannot be done as written, and you can show it — a file and line, "+
			"a command's output, an error — do not work around it silently and do not go on: answer with one JSON object and "+
			"nothing else — no prose around it, no code fence — of exactly this shape:\n%s\n"+
			"Its author will answer, and you will be given the result. An objection without evidence that can be checked "+
			"does not count, and a preference is not an objection. Otherwise answer as usual.", step.ObjectTo, ObjectShape)
	}
	return note.String()
}

// asked is the questions as the halted pipeline's note says them to the person.
func asked(step Step, questions []Question) string {
	var out strings.Builder
	fmt.Fprintf(&out, "Step %q needs your answer before it goes on. Reply and resume:\n", step.ID)
	for i, question := range questions {
		fmt.Fprintf(&out, "\n%d. %s\n", i+1, oneLine(question.Question))
		for _, option := range question.Options {
			if option = oneLine(option); option != "" {
				fmt.Fprintf(&out, "   - %s\n", option)
			}
		}
		if recommended := oneLine(question.Recommended); recommended != "" {
			fmt.Fprintf(&out, "   Recommended: %s\n", recommended)
		}
	}
	return strings.TrimRight(out.String(), "\n")
}

// account is the objection as a card says it: who objected to whom, with what, and the answer.
func (o Objection) account() string {
	var out strings.Builder
	fmt.Fprintf(&out, "Step %q objected to step %q: %s\nEvidence: %s", o.From, o.To, o.Claim, o.Evidence)
	if o.Answer != "" {
		fmt.Fprintf(&out, "\nStep %q answered: %s", o.To, o.Answer)
	}
	return out.String()
}

// objectionFor is what the objected step is told, in the conversation it gave its answer in.
func objectionFor(o Objection) string {
	return fmt.Sprintf("Step %q, working from your answer, objects to it and has stopped:\n\n%s\n\nEvidence:\n%s\n\n"+
		"Check the evidence yourself before you answer. If it holds, correct your answer. If it does not, keep your answer "+
		"and say why, with what shows it — the step will be told. Either way, say in a line which of the two you did.",
		o.From, o.Claim, o.Evidence)
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// clip keeps the first limit characters of text, on a rune's edge, and says when it cut.
func clip(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}
