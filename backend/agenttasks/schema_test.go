package agenttasks_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// The two schemas an engine's answer is held to are written by hand, not inferred from the structs
// they are decoded into: inference loses `verdict`'s enum and makes every list `["null","array"]`,
// which no engine was measured to accept. What inference is good for is this — saying when the
// hand-written schema and the struct stop naming the same fields.

// shape is what a schema says about structure, with what the two sides are allowed to differ in
// (enums, nullability, where a definition is written) left out.
type shape struct {
	Kind       string
	Required   []string
	Closed     bool
	Properties map[string]shape
	Items      *shape
}

// written reads the shape of a hand-written schema, following its `$ref`s.
func written(t *testing.T, root, node map[string]any) shape {
	t.Helper()
	if ref, is := node["$ref"].(string); is {
		name, found := strings.CutPrefix(ref, "#/$defs/")
		require.True(t, found, ref)
		defs, _ := root["$defs"].(map[string]any)
		target, _ := defs[name].(map[string]any)
		require.NotNil(t, target, ref)
		return written(t, root, target)
	}
	out := shape{}
	out.Kind, _ = node["type"].(string)
	if required, has := node["required"].([]any); has {
		for _, name := range required {
			out.Required = append(out.Required, name.(string))
		}
		slices.Sort(out.Required)
	}
	if closed, has := node["additionalProperties"].(bool); has {
		out.Closed = !closed
	}
	if properties, has := node["properties"].(map[string]any); has {
		out.Properties = make(map[string]shape, len(properties))
		for name, property := range properties {
			out.Properties[name] = written(t, root, property.(map[string]any))
		}
	}
	if items, has := node["items"].(map[string]any); has {
		inner := written(t, root, items)
		out.Items = &inner
	}
	return out
}

// inferred reads the shape of what the struct says.
func inferred(schema *jsonschema.Schema) shape {
	out := shape{Kind: schema.Type}
	for _, kind := range schema.Types {
		if kind != "null" {
			out.Kind = kind // a Go slice may be nil; the hand-written schema asks for the list
		}
	}
	out.Required = slices.Clone(schema.Required)
	slices.Sort(out.Required)
	if schema.AdditionalProperties != nil {
		// `false` is written as the schema that matches nothing.
		raw, _ := json.Marshal(schema.AdditionalProperties)
		out.Closed = string(raw) == "false"
	}
	if len(schema.Properties) > 0 {
		out.Properties = make(map[string]shape, len(schema.Properties))
		for name, property := range schema.Properties {
			out.Properties[name] = inferred(property)
		}
	}
	if schema.Items != nil {
		inner := inferred(schema.Items)
		out.Items = &inner
	}
	return out
}

func TestTheWrittenSchemasNameWhatTheirStructsDo(t *testing.T) {
	cases := map[string]struct {
		written string
		infer   func() (*jsonschema.Schema, error)
	}{
		"a reviewer's verdict": {agenttasks.VerdictSchema, func() (*jsonschema.Schema, error) { return jsonschema.For[agenttasks.Verdict](nil) }},
		"a lead's plan":        {agenttasks.PlanSchema, func() (*jsonschema.Schema, error) { return jsonschema.For[agenttasks.Plan](nil) }},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			var root map[string]any
			require.NoError(t, json.Unmarshal([]byte(test.written), &root))
			fromStruct, err := test.infer()
			require.NoError(t, err)

			want := inferred(fromStruct)
			got := written(t, root, root)

			assert.Equal(t, want, got, "the hand-written schema and the struct it is decoded into have drifted apart")
			assert.True(t, got.Closed, "an answer with anything else in it is refused")
			assert.Len(t, got.Required, len(got.Properties), "every field is required: an engine held to a schema omits what is optional")
		})
	}
}

// An engine that cannot be held to a schema (AI-061: OpenCode, agy) answers in prose unless the
// prompt itself says what the answer looks like — measured with OpenCode 1.19.6, whose lead
// answered a plan in Markdown until it was told.
func TestAPromptWhoseAnswerIsReadAsAnObjectSaysItsShape(t *testing.T) {
	requiredOf := func(t *testing.T, schema string) []string {
		t.Helper()
		var root struct {
			Required []string `json:"required"`
		}
		require.NoError(t, json.Unmarshal([]byte(schema), &root))
		require.NotEmpty(t, root.Required)
		return root.Required
	}

	t.Run("the lead's plan", func(t *testing.T) {
		b := newBench(t)
		b.engine.script = []agenttasks.Outcome{{Text: chainPlan}}
		b.engine.outcome = agenttasks.Outcome{Text: "Did my part."}
		b.teamed(t)

		prompt := b.engine.asked()[0].Prompt
		assert.True(t, strings.HasSuffix(prompt, agenttasks.PlanShape), "the shape is the last thing the lead reads")
		assert.Contains(t, prompt, "one JSON object and nothing else")
		for _, field := range requiredOf(t, agenttasks.PlanSchema) {
			assert.Contains(t, agenttasks.PlanShape, `"`+field+`"`)
		}
	})

	t.Run("the reviewer's verdict", func(t *testing.T) {
		b := newBench(t)
		b.place.diff = "diff --git a/export.go b/export.go"
		b.engine.script = said("1. touch export.go", "Added the export.", verdictOK)
		b.startPipeline(t, planReview)
		b.finished(t)

		turns := b.engine.asked()
		require.Len(t, turns, 3)
		assert.NotContains(t, turns[0].Prompt, "JSON object", "a step that answers in prose is not asked for an object")
		assert.True(t, strings.HasSuffix(turns[2].Prompt, agenttasks.VerdictShape))
		for _, field := range requiredOf(t, agenttasks.VerdictSchema) {
			assert.Contains(t, agenttasks.VerdictShape, `"`+field+`"`)
		}
	})
}

// What inference cannot say, and so what the hand-written schema is kept for.
func TestAVerdictIsOneOfTwoWords(t *testing.T) {
	var root struct {
		Properties struct {
			Verdict struct {
				Enum []string `json:"enum"`
			} `json:"verdict"`
		} `json:"properties"`
	}
	require.NoError(t, json.Unmarshal([]byte(agenttasks.VerdictSchema), &root))
	assert.Equal(t, []string{"ok", "fix"}, root.Properties.Verdict.Enum)
}
