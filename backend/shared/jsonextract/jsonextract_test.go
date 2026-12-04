package jsonextract_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/code-flow/backend/shared/jsonextract"
)

func TestFirstObject(t *testing.T) {
	tests := []struct {
		name   string
		answer string
		want   string
		found  bool
	}{
		{"the whole answer", `{"a":1}`, `{"a":1}`, true},
		{"after a sentence", "Here it is:\n{\"a\":1}", `{"a":1}`, true},
		{"inside a fence", "```json\n{\"a\":{\"b\":\"}\"}}\n```", `{"a":{"b":"}"}}`, true},
		{"skips a brace that does not parse", `{oops} then {"a":2}`, `{"a":2}`, true},
		{"none", "no json here", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found := jsonextract.FirstObject(tt.answer)
			assert.Equal(t, tt.found, found)
			assert.Equal(t, tt.want, string(got))
		})
	}
}
