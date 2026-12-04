package ai_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
)

// AI-061: each engine is handed the output schema in its own dialect, and refusing the schema
// never refuses the run.

const tinySchema = `{"type":"object","additionalProperties":false,"required":["a"],"properties":{"a":{"type":"string"}}}`

func TestClaudeTakesTheSchemaAsAFlagAndAnswersTheStructuredOutput(t *testing.T) {
	assert.NotContains(t, claudeArgs(ai.Invocation{}), "--json-schema")
	args := ai.ClaudeCommands{}.BuildCommand(ai.Invocation{OutputSchema: tinySchema})
	require.Contains(t, args, "--json-schema")
	assert.Equal(t, tinySchema, args[len(args)-1], "the schema is one argument, verbatim")

	stream := `{"type":"assistant"}` + "\n" +
		`{"type":"result","is_error":false,"result":"Listo, aquí tienes la revisión.","structured_output":{"a":"x"},"session_id":"s"}`
	result, err := ai.ClaudeInterpreter{Binary: "claude"}.Interpret(stream, "", 0)
	require.NoError(t, err)
	assert.JSONEq(t, `{"a":"x"}`, result.Text, "the object is the answer, not the sentence about it")

	plain := `{"type":"result","is_error":false,"result":"hola","structured_output":null}`
	result, err = ai.ClaudeInterpreter{Binary: "claude"}.Interpret(plain, "", 0)
	require.NoError(t, err)
	assert.Equal(t, "hola", result.Text)
}

func TestCodexReadsTheSchemaFromAScratchFileItCleansUp(t *testing.T) {
	commands, cleanup, err := ai.PrepareCodex(ai.Invocation{OutputSchema: tinySchema})
	require.NoError(t, err)

	require.NotEmpty(t, commands.SchemaPath)
	assert.True(t, ai.IsScratchPath(commands.SchemaPath), "the start-up sweep recognises it")
	written, err := os.ReadFile(commands.SchemaPath)
	require.NoError(t, err)
	assert.Equal(t, tinySchema, string(written))
	assert.Contains(t, argsOf(commands, ai.Invocation{}), "--output-schema "+commands.SchemaPath)

	cleanup()
	_, err = os.Stat(commands.SchemaPath)
	assert.True(t, os.IsNotExist(err))

	none, _, err := ai.PrepareCodex(ai.Invocation{})
	require.NoError(t, err)
	assert.NotContains(t, argsOf(none, ai.Invocation{}), "--output-schema")
}

// recordingServer answers 400 to a body carrying the schema field when refuse is set, and keeps
// every body it was sent.
func recordingServer(t *testing.T, schemaField string, refuse bool, reply string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		mu.Lock()
		bodies = append(bodies, string(body))
		mu.Unlock()
		if refuse && strings.Contains(string(body), `"`+schemaField+`"`) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"unsupported"}}`))
			return
		}
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(server.Close)
	return server, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), bodies...)
	}
}

func TestOllamaSendsTheSchemaAsFormatAndDropsItWhenRefused(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		server, bodies := recordingServer(t, "format", refuse, `{"message":{"role":"assistant","content":"{\"a\":\"x\"}"}}`)
		engine := ai.NewHTTPEngine(server.Client(), nil, "ollama")

		result, err := engine.Complete(t.Context(), server.URL, ai.Invocation{Model: "m", Prompt: "p", OutputSchema: tinySchema})
		require.NoError(t, err)
		assert.Equal(t, `{"a":"x"}`, result.Text)

		sent := bodies()
		assert.Contains(t, sent[0], `"format":{"type":"object"`)
		if refuse {
			require.Len(t, sent, 2, "refused once, then sent without the field")
			assert.NotContains(t, sent[1], `"format"`)
		} else {
			assert.Len(t, sent, 1)
		}
	}
}

type fixedSecrets map[string]string

func (s fixedSecrets) Get(key string) (string, error) {
	if value, ok := s[key]; ok {
		return value, nil
	}
	return "", errors.New("missing")
}

func TestOpenAISendsAStrictJSONSchemaResponseFormat(t *testing.T) {
	server, bodies := recordingServer(t, "response_format", true,
		`{"choices":[{"message":{"role":"assistant","content":"{\"a\":\"x\"}"}}]}`)
	engine := ai.NewHTTPEngine(server.Client(), fixedSecrets{"ai-api-key:openai": "k"}, "openai")

	result, err := engine.Complete(t.Context(), server.URL, ai.Invocation{Model: "gpt", Prompt: "p", OutputSchema: tinySchema})
	require.NoError(t, err)
	assert.Equal(t, `{"a":"x"}`, result.Text)

	sent := bodies()
	require.Len(t, sent, 2)
	assert.Contains(t, sent[0], `"response_format":{"json_schema":{"name":"codeflow_answer","schema":{"type":"object"`)
	assert.Contains(t, sent[0], `"strict":true`)
	assert.NotContains(t, sent[1], "response_format")
}
