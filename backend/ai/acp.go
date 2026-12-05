package ai

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/safego"
)

// One turn of an agent over the Agent Client Protocol (AI-063).
//
// The protocol is newline-delimited JSON-RPC 2.0 over the agent's stdio, version 1. A turn is four
// calls — `initialize`, `session/new` (or `session/load`), `session/set_config_option` for the
// model, `session/prompt` — and, while the last one is open, the agent's notifications
// (`session/update`) and its requests for permission, which this side answers.
//
// Written by hand rather than on an SDK: the one Go SDK is before 1.0 and published five releases
// in a day, and what a turn needs of the protocol is this file. Everything here speaks to a
// reader and a writer, not to a process — acpprocess.go owns the process — so the protocol is
// tested against an agent that is a goroutine. The reader runs until the agent's output ends,
// which is after the turn: the caller ends the agent and waits for it.

// acpProtocolVersion is the only version this client speaks.
const acpProtocolVersion = 1

// The JSON-RPC error a request for something this client does not do is answered with.
const acpMethodNotFound = -32601

// acpCancelGrace is how long a cancelled turn is given to end on its own before its process is
// killed: the protocol asks the agent to answer the open prompt with `cancelled`.
const acpCancelGrace = 5 * time.Second

type acpMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *acpError       `json:"error,omitempty"`
}

type acpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *acpError) Error() string { return e.Message }

// acpConfigOption is one thing a session lets the client choose — its model, its mode.
type acpConfigOption struct {
	ID           string `json:"id"`
	Category     string `json:"category"`
	CurrentValue string `json:"currentValue"`
	Options      []struct {
		Value string `json:"value"`
	} `json:"options"`
}

func (o acpConfigOption) offers(value string) bool {
	for _, option := range o.Options {
		if option.Value == value {
			return true
		}
	}
	return false
}

type acpPermissionOption struct {
	OptionID string `json:"optionId"`
	Kind     string `json:"kind"`
}

// acpUsage is what a prompt's answer says it spent. Optional in the protocol.
type acpUsage struct {
	InputTokens       int64 `json:"inputTokens"`
	OutputTokens      int64 `json:"outputTokens"`
	CachedReadTokens  int64 `json:"cachedReadTokens"`
	CachedWriteTokens int64 `json:"cachedWriteTokens"`
}

// acpIO is what a turn needs of the world around it.
type acpIO struct {
	// To and From are the agent's stdin and stdout.
	To   io.Writer
	From io.Reader
	// Stop is closed when the turn is to end early; nil never stops it.
	Stop <-chan struct{}
	// Touch is called on every message read, for the silence deadline; Line shows one line in the
	// activity log. Either may be nil.
	Touch func()
	Line  func(string)
}

// acpClient is the connection: requests out, answers matched back, everything else handed on.
type acpClient struct {
	io acpIO

	writing sync.Mutex

	mu      sync.Mutex
	next    int64
	waiting map[int64]chan acpMessage

	// closed is closed when the agent's output ends; nothing arrives after it.
	closed chan struct{}

	turn *acpTurn
}

// acpTurn is what the notifications of one turn add up to.
type acpTurn struct {
	readOnly bool
	line     func(string)

	mu sync.Mutex
	// listening is false while a loaded session replays its history, which is not this turn's.
	listening bool
	text      strings.Builder
	// pending is the tail of the answer not yet shown: the log is shown by lines.
	pending strings.Builder
	// cost is the session's running total as last reported, and costKnown whether it ever was.
	cost      float64
	costKnown bool
	denied    int
	// announced are the tool calls already shown in the log, by id.
	announced map[string]bool
}

func newACPClient(conn acpIO, readOnly bool) *acpClient {
	return &acpClient{
		io:      conn,
		waiting: make(map[int64]chan acpMessage, 2),
		closed:  make(chan struct{}),
		turn:    &acpTurn{readOnly: readOnly, line: conn.Line, announced: make(map[string]bool, 8)},
	}
}

var (
	errACPClosed  = errors.New("the agent closed the connection")
	errACPStopped = errors.New("the turn was stopped")
)

// read is the connection's one reader. It ends when the agent's output does.
func (c *acpClient) read() {
	defer close(c.closed)

	reader := bufio.NewReader(c.io.From)
	for {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			if c.io.Touch != nil {
				c.io.Touch()
			}
			c.dispatch(line)
		}
		if err != nil {
			return
		}
	}
}

func (c *acpClient) dispatch(line []byte) {
	var message acpMessage
	if json.Unmarshal(line, &message) != nil {
		// Not the protocol: an agent that prints a banner on stdout. Shown, never fatal.
		if c.io.Line != nil {
			c.io.Line(strings.TrimSpace(string(line)))
		}
		return
	}

	switch {
	case message.Method != "" && len(message.ID) > 0:
		c.answer(message)
	case message.Method != "":
		if message.Method == "session/update" {
			c.turn.update(message.Params)
		}
	default:
		var id int64
		if json.Unmarshal(message.ID, &id) != nil {
			return
		}
		c.mu.Lock()
		waiter := c.waiting[id]
		delete(c.waiting, id)
		c.mu.Unlock()
		if waiter != nil {
			waiter <- message
		}
	}
}

// answer replies to a request from the agent. Permission is the one this client grants or refuses;
// the rest — files, terminals — it never offered, and says so.
func (c *acpClient) answer(request acpMessage) {
	reply := acpMessage{JSONRPC: "2.0", ID: request.ID}
	if request.Method == "session/request_permission" {
		reply.Result = c.turn.permission(request.Params)
	} else {
		reply.Error = &acpError{Code: acpMethodNotFound, Message: "Method not found"}
	}
	// Best-effort: an agent that stopped reading has ended, and the open call reports that.
	_ = c.send(reply)
}

func (c *acpClient) send(message acpMessage) error {
	encoded, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("encode %s: %w", message.Method, err)
	}
	c.writing.Lock()
	defer c.writing.Unlock()
	_, err = c.io.To.Write(append(encoded, '\n'))
	return err
}

// call sends a request and waits for its answer, the end of the connection or the stop.
func (c *acpClient) call(method string, params, into any) error {
	answer, err := c.begin(method, params)
	if err != nil {
		return err
	}
	select {
	case message := <-answer:
		return decodeACP(method, message, into)
	case <-c.closed:
		return errACPClosed
	case <-c.io.Stop:
		return errACPStopped
	}
}

func (c *acpClient) begin(method string, params any) (chan acpMessage, error) {
	encoded, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("encode %s: %w", method, err)
	}

	c.mu.Lock()
	c.next++
	id := c.next
	answer := make(chan acpMessage, 1)
	c.waiting[id] = answer
	c.mu.Unlock()

	rawID, _ := json.Marshal(id) // an int64 always encodes
	if err := c.send(acpMessage{JSONRPC: "2.0", ID: rawID, Method: method, Params: encoded}); err != nil {
		return nil, errACPClosed
	}
	return answer, nil
}

func decodeACP(method string, message acpMessage, into any) error {
	if message.Error != nil {
		return fmt.Errorf("%s: %w", method, message.Error)
	}
	if into == nil || len(message.Result) == 0 {
		return nil
	}
	if err := json.Unmarshal(message.Result, into); err != nil {
		return fmt.Errorf("%s answered something unreadable: %w", method, err)
	}
	return nil
}

func (c *acpClient) notify(method string, params any) {
	encoded, err := json.Marshal(params)
	if err != nil {
		return
	}
	// Best-effort, like every write to an agent that may have ended.
	_ = c.send(acpMessage{JSONRPC: "2.0", Method: method, Params: encoded})
}

// ---- what a turn hears ----------------------------------------------------------------------------

// update takes one `session/update`.
func (t *acpTurn) update(params json.RawMessage) {
	var notification struct {
		Update struct {
			Kind string `json:"sessionUpdate"`
			// Content is one block for a message chunk and a list for a tool call, so it is
			// decoded only where it is a block.
			Content    json.RawMessage `json:"content"`
			ToolCallID string          `json:"toolCallId"`
			Title      string          `json:"title"`
			Status     string          `json:"status"`
			RawInput   struct {
				Command  string `json:"command"`
				FilePath string `json:"filePath"`
				Pattern  string `json:"pattern"`
			} `json:"rawInput"`
			Cost *struct {
				Amount   float64 `json:"amount"`
				Currency string  `json:"currency"`
			} `json:"cost"`
		} `json:"update"`
	}
	if json.Unmarshal(params, &notification) != nil {
		return
	}
	update := notification.Update

	t.mu.Lock()
	defer t.mu.Unlock()

	// The session's running cost is read even while a loaded session replays: what this turn
	// spent is the total after it less the total before.
	if update.Kind == "usage_update" && update.Cost != nil && strings.EqualFold(update.Cost.Currency, "USD") {
		t.cost, t.costKnown = update.Cost.Amount, true
	}
	if !t.listening {
		return
	}

	switch update.Kind {
	case "agent_message_chunk":
		var block struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(update.Content, &block) != nil {
			return
		}
		t.text.WriteString(block.Text)
		t.show(block.Text)
	case "tool_call", "tool_call_update":
		// Measured: a call is announced `pending` with nothing but the tool's name, and what it
		// is about — the command, the file — arrives with the first update. Shown once, then.
		if update.Status == "pending" || update.Title == "" || t.announced[update.ToolCallID] {
			return
		}
		t.announced[update.ToolCallID] = true
		detail := cmp.Or(update.RawInput.Command, update.RawInput.FilePath, update.RawInput.Pattern)
		if detail == update.Title {
			detail = ""
		}
		t.flush()
		if t.line != nil {
			t.line(strings.TrimSpace("▸ " + update.Title + " " + detail))
		}
	}
}

// show adds to the log's pending tail and emits the lines it completes.
func (t *acpTurn) show(text string) {
	if t.line == nil {
		return
	}
	t.pending.WriteString(text)
	complete, rest, found := strings.CutLast(t.pending.String(), "\n")
	if !found {
		return
	}
	for line := range strings.SplitSeq(complete, "\n") {
		t.line(line)
	}
	t.pending.Reset()
	t.pending.WriteString(rest)
}

func (t *acpTurn) flush() {
	if t.line == nil || t.pending.Len() == 0 {
		return
	}
	t.line(t.pending.String())
	t.pending.Reset()
}

// mutatingKinds are the tool kinds that can change the checkout. `other` is among them: a tool
// that does not say what it is cannot be taken for a reader.
var mutatingKinds = map[string]bool{
	"edit": true, "delete": true, "move": true, "execute": true, "switch_mode": true, "other": true, "": true,
}

// permission answers one `session/request_permission`.
//
// A turn that may write grants what is asked once: asking for the work was the opt-in (AI-026). A
// turn held to reading refuses whatever could change the checkout — which is what makes it
// read-only here, since the agent's own configuration may allow everything.
func (t *acpTurn) permission(params json.RawMessage) json.RawMessage {
	var request struct {
		ToolCall struct {
			Kind  string `json:"kind"`
			Title string `json:"title"`
		} `json:"toolCall"`
		Options []acpPermissionOption `json:"options"`
	}
	_ = json.Unmarshal(params, &request) // an unreadable request has no options, and is cancelled below

	wanted := []string{"allow_once", "allow_always"}
	refusing := t.readOnly && mutatingKinds[request.ToolCall.Kind]
	if refusing {
		wanted = []string{"reject_once", "reject_always"}
		t.mu.Lock()
		t.denied++
		t.mu.Unlock()
		if t.line != nil {
			t.line("✕ refused in a read-only turn: " + strings.TrimSpace(request.ToolCall.Kind+" "+request.ToolCall.Title))
		}
	}

	for _, kind := range wanted {
		for _, option := range request.Options {
			if option.Kind == kind {
				outcome, _ := json.Marshal(map[string]any{ // two strings always encode
					"outcome": map[string]string{"outcome": "selected", "optionId": option.OptionID},
				})
				return outcome
			}
		}
	}
	// Nothing to pick that means what is wanted: cancelling grants nothing.
	return json.RawMessage(`{"outcome":{"outcome":"cancelled"}}`)
}

// ---- the turn -------------------------------------------------------------------------------------

// ErrACPModelNotOffered refuses a turn on a model the agent does not list.
var ErrACPModelNotOffered = errors.New("the agent does not offer that model")

// runACPTurn drives one turn over an open connection and answers what it came to.
//
// The caller owns the process: it starts the agent before, and ends it after.
func runACPTurn(conn acpIO, inv Invocation) (Result, error) {
	client := newACPClient(conn, inv.ReadOnly)
	safego.Go("ai-acp-read", client.read)

	var hello struct {
		ProtocolVersion   int `json:"protocolVersion"`
		AgentCapabilities struct {
			LoadSession bool `json:"loadSession"`
		} `json:"agentCapabilities"`
	}
	// No capability is offered: the agent reads and writes the checkout itself, and a client that
	// offered to do it would have to be trusted with every path it was handed.
	err := client.call("initialize", map[string]any{
		"protocolVersion":    acpProtocolVersion,
		"clientCapabilities": map[string]any{},
		"clientInfo":         map[string]string{"name": "codeflow", "title": "CodeFlow", "version": "1"},
	}, &hello)
	if err != nil {
		return Result{}, err
	}
	if hello.ProtocolVersion != acpProtocolVersion {
		return Result{}, fmt.Errorf("the agent speaks version %d of the protocol, and this speaks %d",
			hello.ProtocolVersion, acpProtocolVersion)
	}

	sessionID, options, err := client.session(inv, hello.AgentCapabilities.LoadSession)
	if err != nil {
		return Result{}, err
	}
	if err := client.configure(sessionID, options, inv); err != nil {
		return Result{}, err
	}

	turn := client.turn
	turn.mu.Lock()
	turn.listening = true
	costBefore := turn.cost
	turn.mu.Unlock()

	var answer struct {
		StopReason string    `json:"stopReason"`
		Usage      *acpUsage `json:"usage"`
	}
	err = client.prompt(sessionID, composeBrief(inv), &answer)

	turn.mu.Lock()
	turn.flush()
	text := strings.TrimSpace(turn.text.String())
	costAfter, costKnown := turn.cost, turn.costKnown
	turn.mu.Unlock()

	if err != nil {
		return Result{SessionID: sessionID}, err
	}

	result := Result{Text: text, SessionID: sessionID}
	if answer.Usage != nil || costKnown {
		usage := Usage{}
		if answer.Usage != nil {
			// Measured on OpenCode 1.19.6: input excludes what was read from the cache.
			usage.BilledTokens = answer.Usage.InputTokens + answer.Usage.OutputTokens + answer.Usage.CachedWriteTokens
			usage.CachedTokens = answer.Usage.CachedReadTokens
		}
		if costKnown {
			usage.CostUSD = max(0, costAfter-costBefore)
		}
		result.Usage = &usage
	}

	switch answer.StopReason {
	case "end_turn":
		if text == "" {
			// Measured: an agent whose provider refused the request ends the turn normally, with
			// no text and nothing spent. Read as a success it is an agent that did the work and
			// said nothing.
			return result, errACPSilent
		}
		return result, nil
	case "cancelled":
		return result, errACPStopped
	default:
		return result, fmt.Errorf("the agent stopped before finishing (%s)", answer.StopReason)
	}
}

// errACPSilent is a turn that ended normally having said nothing.
var errACPSilent = errors.New("the agent ended the turn without an answer")

// session opens the conversation: the one the invocation continues, when the agent can load it, or
// a new one.
func (c *acpClient) session(inv Invocation, canLoad bool) (string, []acpConfigOption, error) {
	var opened struct {
		SessionID     string            `json:"sessionId"`
		ConfigOptions []acpConfigOption `json:"configOptions"`
	}
	params := map[string]any{"cwd": inv.WorkingDir, "mcpServers": []any{}}

	if inv.SessionID != "" && canLoad {
		params["sessionId"] = inv.SessionID
		if err := c.call("session/load", params, &opened); err != nil {
			if errors.Is(err, errACPClosed) || errors.Is(err, errACPStopped) {
				return "", nil, err
			}
			// The same sentence a dead `opencode run` session gets: the raw error names an id
			// nobody chose and gives no hint the conversation is simply gone.
			// A sentence for the person, full stop included, hence not `errors.New`.
			return "", nil, fmt.Errorf("%s", staleSessionHint)
		}
		return inv.SessionID, opened.ConfigOptions, nil
	}

	if err := c.call("session/new", params, &opened); err != nil {
		return "", nil, err
	}
	if opened.SessionID == "" {
		return "", nil, errors.New("the agent opened a session without an id")
	}
	return opened.SessionID, opened.ConfigOptions, nil
}

// configure chooses the model, and for a read-only turn the agent's planning mode where it has one.
func (c *acpClient) configure(sessionID string, options []acpConfigOption, inv Invocation) error {
	for _, option := range options {
		var value string
		switch {
		case option.Category == "model" && inv.Model != "":
			if !option.offers(inv.Model) {
				return fmt.Errorf("%w: %s", ErrACPModelNotOffered, inv.Model)
			}
			value = inv.Model
		case option.Category == "mode" && inv.ReadOnly && option.offers(acpPlanMode):
			// Belt and braces with the refusals in `permission`: an agent configured to allow
			// everything never asks, and its planning mode is what holds it then.
			value = acpPlanMode
		}
		if value == "" || value == option.CurrentValue {
			continue
		}
		err := c.call("session/set_config_option",
			map[string]string{"sessionId": sessionID, "configId": option.ID, "value": value}, nil)
		if err != nil {
			return err
		}
	}
	return nil
}

// acpPlanMode is the mode an agent that has one reads and plans in without editing.
const acpPlanMode = "plan"

// prompt sends the turn and waits for it to end. A stop asks the agent to cancel and gives it a
// moment to answer; what the turn had said by then is kept either way.
func (c *acpClient) prompt(sessionID, text string, into any) error {
	answer, err := c.begin("session/prompt", map[string]any{
		"sessionId": sessionID,
		"prompt":    []map[string]string{{"type": "text", "text": text}},
	})
	if err != nil {
		return err
	}

	select {
	case message := <-answer:
		return decodeACP("session/prompt", message, into)
	case <-c.closed:
		return errACPClosed
	case <-c.io.Stop:
	}

	c.notify("session/cancel", map[string]string{"sessionId": sessionID})
	grace := time.NewTimer(acpCancelGrace)
	defer grace.Stop()
	select {
	case <-answer:
	case <-c.closed:
	case <-grace.C:
	}
	return errACPStopped
}
