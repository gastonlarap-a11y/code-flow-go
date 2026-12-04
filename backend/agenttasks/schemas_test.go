package agenttasks_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/agenttasks"
)

// The schemas an agent's answer is held to are written as text and read back by Go structs, and
// nothing else joins the two. Each must be valid JSON in the strict dialect every engine accepts
// — no property left out of `required`, no additional properties — and, where the struct it is
// decoded into is exported, name exactly that struct's fields.
func TestTheAgentSchemasAreStrictAndNameWhatTheirStructsRead(t *testing.T) {
	tests := []struct {
		name   string
		schema string
		// reads is a value of the struct the answer is decoded into, with every slice filled so
		// its element's fields are seen too; nil when that struct is not exported.
		reads any
	}{
		{
			name: "a reviewer's verdict", schema: agenttasks.VerdictSchema,
			reads: agenttasks.Verdict{
				Must: []agenttasks.Remark{{}}, Should: []agenttasks.Remark{{}}, Nit: []agenttasks.Remark{{}},
			},
		},
		{
			name: "a lead's plan", schema: agenttasks.PlanSchema,
			reads: agenttasks.Plan{Items: []agenttasks.PlanItem{{DependsOn: []string{"a"}}}},
		},
		{name: "a judge's ranking", schema: agenttasks.JudgeSchema},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var schema map[string]any
			require.NoError(t, json.Unmarshal([]byte(tt.schema), &schema))
			assertStrict(t, "$", schema)
			definitions, _ := schema["$defs"].(map[string]any)
			for name, definition := range definitions {
				assertStrict(t, "$defs."+name, definition.(map[string]any))
			}

			if tt.reads == nil {
				return
			}
			encoded, err := json.Marshal(tt.reads)
			require.NoError(t, err)
			var value map[string]any
			require.NoError(t, json.Unmarshal(encoded, &value))
			assertSameFields(t, "$", schema, schema, value)
		})
	}
}

// assertStrict walks every object schema, as `findings` does for the review's.
func assertStrict(t *testing.T, at string, node map[string]any) {
	t.Helper()
	if properties, ok := node["properties"].(map[string]any); ok {
		assert.Equal(t, false, node["additionalProperties"], at)
		required, _ := node["required"].([]any)
		assert.Len(t, required, len(properties), "%s: every property must be required", at)
		for name, child := range properties {
			if object, ok := child.(map[string]any); ok {
				assertStrict(t, at+"."+name, object)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		assertStrict(t, at+"[]", items)
	}
}

// assertSameFields holds an object schema's properties to the keys a struct marshals to, and
// follows arrays of objects into their first element — through a `$ref` into the root's `$defs`
// where the items are one.
func assertSameFields(t *testing.T, at string, root, schema map[string]any, value map[string]any) {
	t.Helper()
	properties, _ := schema["properties"].(map[string]any)
	assert.Equal(t, slices.Sorted(maps.Keys(value)), slices.Sorted(maps.Keys(properties)), at)

	for name, child := range properties {
		object, _ := child.(map[string]any)
		items, _ := object["items"].(map[string]any)
		elements, _ := value[name].([]any)
		if items == nil || len(elements) == 0 {
			continue
		}
		if reference, ok := items["$ref"].(string); ok {
			definitions, _ := root["$defs"].(map[string]any)
			items, _ = definitions[strings.TrimPrefix(reference, "#/$defs/")].(map[string]any)
			require.NotNil(t, items, "%s.%s: %s names no definition", at, name, reference)
		}
		if element, ok := elements[0].(map[string]any); ok {
			assertSameFields(t, at+"."+name+"[]", root, items, element)
		}
	}
}
