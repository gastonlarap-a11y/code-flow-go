package ai

import (
	"bufio"
	"encoding/json"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// One turn over the Agent Client Protocol (AI-063), against an agent that is a goroutine.

// fakeAgent is the other end of the connection. `prompt` is what it does with a turn; everything
// before it — the handshake, the session, the options — it answers the way OpenCode was measured
// to.
type fakeAgent struct {
	t *testing.T

	out *json.Encoder
	in  *bufio.Reader

	// What it offers and how it behaves.
	protocolVersion int
	loadSession     bool
	models          []string
	modes           []string
	loadFails       bool
	// replay is what a loaded session sends before answering the load.
	replay []map[string]any
	prompt func(a *fakeAgent, id json.RawMessage, params map[string]any)

	mu    sync.Mutex
	calls []acpMessage
	// answers are the client's replies to this agent's own requests, by id.
	answers map[string]json.RawMessage
}

func (a *fakeAgent) seen(method string) []map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	found := make([]map[string]any, 0, 1)
	for _, call := range a.calls {
		if call.Method == method {
			var params map[string]any
			require.NoError(a.t, json.Unmarshal(call.Params, &params))
			found = append(found, params)
		}
	}
	return found
}

func (a *fakeAgent) send(message map[string]any) {
	message["jsonrpc"] = "2.0"
	_ = a.out.Encode(message) // a client that hung up is the test's own assertion to make
}

func (a *fakeAgent) result(id json.RawMessage, result any) {
	a.send(map[string]any{"id": id, "result": result})
}

func (a *fakeAgent) update(update map[string]any) {
	a.send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1", "update": update}})
}

func (a *fakeAgent) say(text string) {
	a.update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}})
}

func (a *fakeAgent) cost(amount float64) {
	a.update(map[string]any{"sessionUpdate": "usage_update", "used": 10, "size": 1000,
		"cost": map[string]any{"amount": amount, "currency": "USD"}})
}

// ask requests permission for a tool and returns the client's answer.
func (a *fakeAgent) ask(requestID int, kind string) string {
	a.send(map[string]any{"id": requestID, "method": "session/request_permission", "params": map[string]any{
		"sessionId": "s1",
		"toolCall":  map[string]any{"toolCallId": "t1", "kind": kind, "title": "app.go"},
		"options": []map[string]string{
			{"optionId": "once", "name": "Allow once", "kind": "allow_once"},
			{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
			{"optionId": "no", "name": "Reject", "kind": "reject_once"},
		},
	}})
	raw := a.await(requestID)
	var answer struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	require.NoError(a.t, json.Unmarshal(raw, &answer))
	return answer.Outcome.Outcome + ":" + answer.Outcome.OptionID
}

// await reads until the client has answered request `id`. Called from inside `prompt`, which runs
// on the agent's own reading goroutine, so it does the reading itself.
func (a *fakeAgent) await(id int) json.RawMessage {
	key, _ := json.Marshal(id)
	for {
		a.mu.Lock()
		answer, found := a.answers[string(key)]
		a.mu.Unlock()
		if found {
			return answer
		}
		if !a.readOne() {
			a.t.Errorf("the client hung up before answering request %d", id)
			return nil
		}
	}
}

func (a *fakeAgent) options() []map[string]any {
	choices := func(values []string) []map[string]string {
		list := make([]map[string]string, 0, len(values))
		for _, value := range values {
			list = append(list, map[string]string{"value": value, "name": value})
		}
		return list
	}
	options := make([]map[string]any, 0, 2)
	if len(a.models) > 0 {
		options = append(options, map[string]any{"id": "model", "category": "model", "type": "select",
			"currentValue": a.models[0], "options": choices(a.models)})
	}
	if len(a.modes) > 0 {
		options = append(options, map[string]any{"id": "mode", "category": "mode", "type": "select",
			"currentValue": a.modes[0], "options": choices(a.modes)})
	}
	return options
}

// readOne handles one message from the client; false when the client has hung up.
func (a *fakeAgent) readOne() bool {
	line, err := a.in.ReadBytes('\n')
	if err != nil {
		return false
	}
	var message acpMessage
	require.NoError(a.t, json.Unmarshal(line, &message))

	if message.Method == "" {
		a.mu.Lock()
		if message.Error != nil {
			a.answers[string(message.ID)] = json.RawMessage(`{"error":` + string(mustJSON(a.t, message.Error)) + `}`)
		} else {
			a.answers[string(message.ID)] = message.Result
		}
		a.mu.Unlock()
		return true
	}

	a.mu.Lock()
	a.calls = append(a.calls, message)
	a.mu.Unlock()

	switch message.Method {
	case "initialize":
		a.result(message.ID, map[string]any{
			"protocolVersion":   a.protocolVersion,
			"agentCapabilities": map[string]any{"loadSession": a.loadSession},
		})
	case "session/new":
		a.result(message.ID, map[string]any{"sessionId": "s1", "configOptions": a.options()})
	case "session/load":
		if a.loadFails {
			a.send(map[string]any{"id": message.ID, "error": map[string]any{"code": -32603, "message": "Session not found: ses_x"}})
			return true
		}
		for _, update := range a.replay {
			a.update(update)
		}
		a.result(message.ID, map[string]any{"configOptions": a.options()})
	case "session/set_config_option":
		a.result(message.ID, map[string]any{"configOptions": a.options()})
	case "session/prompt":
		var params map[string]any
		require.NoError(a.t, json.Unmarshal(message.Params, &params))
		a.prompt(a, message.ID, params)
	}
	return true
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return encoded
}

// answered ends a turn the ordinary way.
func answered(text string) func(a *fakeAgent, id json.RawMessage, params map[string]any) {
	return func(a *fakeAgent, id json.RawMessage, _ map[string]any) {
		a.say(text)
		a.result(id, map[string]any{"stopReason": "end_turn",
			"usage": map[string]any{"inputTokens": 120, "outputTokens": 30, "totalTokens": 150}})
	}
}

// connect wires a client's two pipes to an agent and starts it. The returned lines are what the
// turn showed in its log.
func connect(t *testing.T, agent *fakeAgent, stop <-chan struct{}) (acpIO, *[]string) {
	t.Helper()
	toAgent, fromClient := io.Pipe()
	toClient, fromAgent := io.Pipe()

	agent.t = t
	agent.in = bufio.NewReader(toAgent)
	agent.out = json.NewEncoder(fromAgent)
	agent.answers = map[string]json.RawMessage{}
	if agent.protocolVersion == 0 {
		agent.protocolVersion = 1
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for agent.readOne() {
		}
		_ = fromAgent.Close()
	}()
	t.Cleanup(func() {
		_ = fromClient.Close()
		_ = toAgent.Close()
		<-done
	})

	var (
		mu    sync.Mutex
		lines []string
	)
	shown := &lines
	return acpIO{To: fromClient, From: toClient, Stop: stop, Line: func(line string) {
		mu.Lock()
		defer mu.Unlock()
		*shown = append(*shown, line)
	}}, shown
}

func TestAnACPTurnIsFourCallsAndTheAnswerIsItsChunks(t *testing.T) {
	agent := &fakeAgent{models: []string{"mlx/default", "opencode/big"}, modes: []string{"build", "plan"},
		prompt: func(a *fakeAgent, id json.RawMessage, _ map[string]any) {
			a.cost(0.02)
			a.say("Cambié el ")
			// As measured: announced with the tool's name alone, then updated with what it is
			// about — twice — and finished with a list for content.
			a.update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "t1", "title": "edit", "kind": "edit", "status": "pending"})
			for range 2 {
				a.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "title": "edit", "status": "in_progress",
					"rawInput": map[string]any{"filePath": "/repo/app.go"}})
			}
			a.update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "t1", "title": "app.go", "status": "completed",
				"content": []map[string]any{{"type": "content", "content": map[string]any{"type": "text", "text": "Edit applied."}}}})
			a.say("saludo.\nListo.")
			a.cost(0.05)
			a.result(id, map[string]any{"stopReason": "end_turn",
				"usage": map[string]any{"inputTokens": 120, "outputTokens": 30, "totalTokens": 9150,
					"cachedReadTokens": 9000, "cachedWriteTokens": 5}})
		}}
	conn, shown := connect(t, agent, nil)

	result, err := runACPTurn(conn, Invocation{
		SystemPrompt: "You are a backend engineer.", Prompt: "Change the greeting.",
		WorkingDir: "/repo", Model: "opencode/big", AutoApproveEdits: true,
	})

	require.NoError(t, err)
	assert.Equal(t, "Cambié el saludo.\nListo.", result.Text)
	assert.Equal(t, "s1", result.SessionID)
	require.NotNil(t, result.Usage)
	assert.Equal(t, int64(155), result.Usage.BilledTokens, "fresh input, output and cache writes")
	assert.Equal(t, int64(9000), result.Usage.CachedTokens, "cache reads apart")
	assert.InDelta(t, 0.05, result.Usage.CostUSD, 1e-9)

	assert.Equal(t, []map[string]any{{"cwd": "/repo", "mcpServers": []any{}}}, agent.seen("session/new"))
	assert.Equal(t, []map[string]any{{"sessionId": "s1", "configId": "model", "value": "opencode/big"}},
		agent.seen("session/set_config_option"), "the model, and no mode: a turn that may write keeps the agent's own")
	prompts := agent.seen("session/prompt")
	require.Len(t, prompts, 1)
	assert.Equal(t, []any{map[string]any{"type": "text", "text": "You are a backend engineer.\n\nChange the greeting."}},
		prompts[0]["prompt"])
	assert.Equal(t, []string{"Cambié el ", "▸ edit /repo/app.go", "saludo.", "Listo."}, *shown,
		"the log is shown by lines, and a tool once, when what it is about is known")
}

func TestAnACPTurnOffersNoCapability(t *testing.T) {
	agent := &fakeAgent{prompt: func(a *fakeAgent, id json.RawMessage, _ map[string]any) {
		// A file read through the client: never offered, so refused.
		a.send(map[string]any{"id": 77, "method": "fs/read_text_file", "params": map[string]any{"path": "/etc/passwd"}})
		refusal := string(a.await(77))
		a.say(refusal)
		a.result(id, map[string]any{"stopReason": "end_turn"})
	}}
	conn, _ := connect(t, agent, nil)

	result, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo"})

	require.NoError(t, err)
	assert.Equal(t, map[string]any{}, agent.seen("initialize")[0]["clientCapabilities"])
	assert.Contains(t, result.Text, "-32601")
	assert.Nil(t, result.Usage, "an agent that reported nothing spent is unmeasured, not free")
}

func TestAnACPTurnGrantsWhatAWritingTurnAsksAndRefusesItInAReadOnlyOne(t *testing.T) {
	cases := map[string]struct {
		readOnly bool
		kind     string
		want     string
	}{
		"a writing turn edits":         {false, "edit", "selected:once"},
		"a writing turn runs commands": {false, "execute", "selected:once"},
		"a read-only turn reads":       {true, "read", "selected:once"},
		"a read-only turn searches":    {true, "search", "selected:once"},
		"a read-only turn cannot edit": {true, "edit", "selected:no"},
		"nor delete":                   {true, "delete", "selected:no"},
		"nor run a command":            {true, "execute", "selected:no"},
		"nor use a tool of no kind":    {true, "other", "selected:no"},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			agent := &fakeAgent{modes: []string{"build", "plan"}, prompt: func(a *fakeAgent, id json.RawMessage, _ map[string]any) {
				a.say(a.ask(9, test.kind))
				a.result(id, map[string]any{"stopReason": "end_turn"})
			}}
			conn, _ := connect(t, agent, nil)

			result, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo", ReadOnly: test.readOnly})

			require.NoError(t, err)
			assert.Equal(t, test.want, result.Text)
			modes := agent.seen("session/set_config_option")
			if test.readOnly {
				assert.Equal(t, []map[string]any{{"sessionId": "s1", "configId": "mode", "value": "plan"}}, modes,
					"an agent configured to allow everything never asks: its planning mode holds it")
			} else {
				assert.Empty(t, modes)
			}
		})
	}
}

func TestAnACPTurnContinuesAConversationAndCountsOnlyWhatItSpent(t *testing.T) {
	agent := &fakeAgent{loadSession: true,
		replay: []map[string]any{
			{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "what was said before"}},
			{"sessionUpdate": "usage_update", "used": 5, "size": 1000, "cost": map[string]any{"amount": 0.40, "currency": "USD"}},
		},
		prompt: func(a *fakeAgent, id json.RawMessage, _ map[string]any) {
			a.say("y ahora esto")
			a.cost(0.55)
			a.result(id, map[string]any{"stopReason": "end_turn"})
		}}
	conn, shown := connect(t, agent, nil)

	result, err := runACPTurn(conn, Invocation{Prompt: "sigue", WorkingDir: "/repo", SessionID: "ses_old"})

	require.NoError(t, err)
	assert.Equal(t, "y ahora esto", result.Text, "the replayed history is not this turn's answer")
	assert.Equal(t, "ses_old", result.SessionID)
	assert.Equal(t, []string{"y ahora esto"}, *shown)
	require.NotNil(t, result.Usage)
	assert.InDelta(t, 0.15, result.Usage.CostUSD, 1e-9, "the session's total less what it was before")
	assert.Equal(t, "ses_old", agent.seen("session/load")[0]["sessionId"])
	assert.Empty(t, agent.seen("session/new"))
}

func TestAnACPTurnThatCannotBeHadSaysWhy(t *testing.T) {
	t.Run("a conversation that is gone", func(t *testing.T) {
		agent := &fakeAgent{loadSession: true, loadFails: true}
		conn, _ := connect(t, agent, nil)

		_, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo", SessionID: "ses_x"})

		require.EqualError(t, err, staleSessionHint)
	})

	t.Run("an agent that cannot load starts a new conversation", func(t *testing.T) {
		agent := &fakeAgent{prompt: answered("hola")}
		conn, _ := connect(t, agent, nil)

		result, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo", SessionID: "ses_x"})

		require.NoError(t, err)
		assert.Equal(t, "s1", result.SessionID)
	})

	t.Run("a model the agent does not offer", func(t *testing.T) {
		agent := &fakeAgent{models: []string{"a/one"}, prompt: answered("hola")}
		conn, _ := connect(t, agent, nil)

		_, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo", Model: "b/two"})

		require.ErrorIs(t, err, ErrACPModelNotOffered)
		assert.Empty(t, agent.seen("session/prompt"), "nothing is asked of a model nobody chose")
	})

	t.Run("another version of the protocol", func(t *testing.T) {
		agent := &fakeAgent{protocolVersion: 2}
		conn, _ := connect(t, agent, nil)

		_, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo"})

		require.ErrorContains(t, err, "version 2")
	})

	// Measured against OpenCode: a provider that refuses the request ends the turn normally.
	t.Run("a turn that ended having said nothing", func(t *testing.T) {
		agent := &fakeAgent{prompt: func(a *fakeAgent, id json.RawMessage, _ map[string]any) {
			a.result(id, map[string]any{"stopReason": "end_turn",
				"usage": map[string]any{"inputTokens": 0, "outputTokens": 0, "totalTokens": 0}})
		}}
		conn, _ := connect(t, agent, nil)

		_, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo"})

		require.ErrorIs(t, err, errACPSilent)
	})

	t.Run("a turn the agent gave up on", func(t *testing.T) {
		agent := &fakeAgent{prompt: func(a *fakeAgent, id json.RawMessage, _ map[string]any) {
			a.say("hasta aquí")
			a.result(id, map[string]any{"stopReason": "max_tokens"})
		}}
		conn, _ := connect(t, agent, nil)

		result, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo"})

		require.ErrorContains(t, err, "max_tokens")
		assert.Equal(t, "hasta aquí", result.Text, "what it had said is kept")
	})

	t.Run("an agent that dies mid-turn", func(t *testing.T) {
		agent := &fakeAgent{prompt: func(a *fakeAgent, _ json.RawMessage, _ map[string]any) {
			a.say("empecé")
			_ = a.out // and never answers: the test's cleanup hangs up
		}}
		toAgent, fromClient := io.Pipe()
		toClient, fromAgent := io.Pipe()
		agent.t, agent.in, agent.out, agent.protocolVersion = t, bufio.NewReader(toAgent), json.NewEncoder(fromAgent), 1
		agent.answers = map[string]json.RawMessage{}
		go func() {
			for len(agent.seen("session/prompt")) == 0 && agent.readOne() {
			}
			_ = fromAgent.Close()
		}()
		t.Cleanup(func() { _ = fromClient.Close(); _ = toAgent.Close() })

		_, err := runACPTurn(acpIO{To: fromClient, From: toClient}, Invocation{Prompt: "x", WorkingDir: "/repo"})

		require.ErrorIs(t, err, errACPClosed)
	})
}

func TestStoppingAnACPTurnAsksTheAgentToCancel(t *testing.T) {
	stop := make(chan struct{})
	started := make(chan struct{})
	agent := &fakeAgent{prompt: func(a *fakeAgent, id json.RawMessage, _ map[string]any) {
		a.say("trabajando")
		close(started)
		// The protocol's answer to a cancel: the open prompt ends as `cancelled`.
		for len(a.seen("session/cancel")) == 0 {
			if !a.readOne() {
				return
			}
		}
		a.result(id, map[string]any{"stopReason": "cancelled"})
	}}
	conn, _ := connect(t, agent, stop)

	go func() {
		<-started
		close(stop)
	}()
	began := time.Now()
	result, err := runACPTurn(conn, Invocation{Prompt: "x", WorkingDir: "/repo"})

	require.ErrorIs(t, err, errACPStopped)
	assert.Less(t, time.Since(began), acpCancelGrace, "an agent that answers the cancel is not waited out")
	assert.Equal(t, []map[string]any{{"sessionId": "s1"}}, agent.seen("session/cancel"))
	assert.Equal(t, "s1", result.SessionID, "the conversation can still be continued")
}
