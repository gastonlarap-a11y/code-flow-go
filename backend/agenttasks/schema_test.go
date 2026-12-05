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
