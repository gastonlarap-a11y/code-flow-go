package terminal

import (
	"context"
	"errors"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// An agent in a console can say three things about itself that no amount of watching its output
// would reveal (AGT-022): that the task it was given is finished, that it cannot go on without the
// person, and that something is worth their attention. They are tools on the MCP server every agent
// console is already handed, so any CLI that speaks MCP can call them — not only the one whose
// hooks report its turns.

type taskDoneInput struct {
	Summary string `json:"summary" jsonschema:"one to three sentences: what changed and how it was verified"`
}

type askUserInput struct {
	Question string `json:"question" jsonschema:"the one decision you need, with the options you see"`
}

type notifyInput struct {
	Message string `json:"message" jsonschema:"one sentence the person should see"`
}

// AgentToolsInstructions is what the server tells an agent about these tools.
const AgentToolsInstructions = `
You are running in a CodeFlow agent console, one of several the person watches side by side.
- task_done: call it once, when the task you were given is complete and you have verified it.
- ask_user: call it when you cannot continue without a decision from the person, then stop.
- notify: call it for something they should look at now without your work stopping.
`

// errEmptyDeclaration refuses a declaration with nothing in it: a blank summary or question tells
// the person nothing, and the agent can say why it called.
var errEmptyDeclaration = errors.New("say what in one or two sentences; an empty message is not recorded")

// AgentTools answers what adds the three tools to a server, for the console whose folder is dir —
// the value of SessionEnv in the process the agent started. Nil when dir is empty: outside an agent
// console there is nobody to tell, and a tool that does nothing is worse than no tool.
func AgentTools(dir string) func(*mcp.Server) {
	if dir == "" {
		return nil
	}
	return func(server *mcp.Server) {
		addDeclaration(server, dir, DeclareDone, "task_done",
			"Tell the person the task you were given is complete. Call it once, after verifying your work, with a short summary of what changed. Their console is marked ready for review.",
			"Recorded: the console now shows as ready for review. End your turn.",
			func(in taskDoneInput) string { return in.Summary })
		addDeclaration(server, dir, DeclareAsk, "ask_user",
			"Ask the person for a decision you cannot make yourself. Their console is marked as needing them and shows your question. After calling it, stop and wait for their answer.",
			"Recorded: the console now shows your question. Stop here and wait for the answer.",
			func(in askUserInput) string { return in.Question })
		addDeclaration(server, dir, DeclareNotify, "notify",
			"Draw the person's attention to something without stopping your work: a risk you found, a step that needs them later.",
			"Recorded: the console is flagged for attention. Carry on.",
			func(in notifyInput) string { return in.Message })
	}
}

func addDeclaration[In any](server *mcp.Server, dir string, what Declaration, name, description, recorded string, note func(In) string) {
	closedWorld := false
	tool := &mcp.Tool{
		Name:        name,
		Description: description,
		Annotations: &mcp.ToolAnnotations{OpenWorldHint: &closedWorld},
	}
	mcp.AddTool(server, tool, func(_ context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		text := strings.TrimSpace(note(in))
		if text == "" {
			return nil, nil, errEmptyDeclaration // the SDK turns it into an error result the model can read
		}
		if err := Declare(dir, what, text); err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: recorded}}}, nil, nil
	})
}
