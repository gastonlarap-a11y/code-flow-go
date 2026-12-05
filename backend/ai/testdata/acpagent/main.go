// Command acpagent is a stand-in ACP agent for the runner's tests: a real process, because what
// ExecuteACP has to get right — pipes, the exit after stdin closes, the kill of one that will not
// stop — lives on the process boundary.
//
// ACP_MODE chooses what it does with a prompt: "answer" (the default) says a sentence and ends the
// turn; "hang" never answers and ignores both the cancel and the end of stdin; "refused" ends the
// turn having said nothing, with the reason on stderr.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
}

func reply(id json.RawMessage, result string) {
	fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", id, result)
}

func main() {
	mode := os.Getenv("ACP_MODE")
	reader := bufio.NewReader(os.Stdin)
	for {
		line, err := reader.ReadBytes('\n')
		if err != nil {
			break
		}
		var m message
		if json.Unmarshal(line, &m) != nil {
			continue
		}
		switch m.Method {
		case "initialize":
			reply(m.ID, `{"protocolVersion":1,"agentCapabilities":{}}`)
		case "session/new":
			cwd, _ := os.Getwd()
			fmt.Fprintln(os.Stderr, "session in "+cwd)
			reply(m.ID, `{"sessionId":"ses_test"}`)
		case "session/prompt":
			switch mode {
			case "hang":
				fmt.Println(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"working\n"}}}}`)
				time.Sleep(time.Hour)
			case "refused":
				fmt.Fprintln(os.Stderr, "Error: 401 unauthorized — run `agent auth login`")
				reply(m.ID, `{"stopReason":"end_turn"}`)
			default:
				fmt.Println(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"done over the protocol"}}}}`)
				fmt.Println(`{"jsonrpc":"2.0","method":"session/update","params":{"update":{"sessionUpdate":"usage_update","used":1,"size":10,"cost":{"amount":0.25,"currency":"USD"}}}}`)
				reply(m.ID, `{"stopReason":"end_turn","usage":{"inputTokens":7,"outputTokens":3,"totalTokens":10}}`)
			}
		}
	}
	if mode == "hang" {
		time.Sleep(time.Hour)
	}
}
