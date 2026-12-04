package ai

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOnlyARefusedSchemaFlagIsRetriedWithoutIt(t *testing.T) {
	tests := []struct {
		message string
		retried bool
	}{
		{"claude exited with an error (exit status: 1): error: unknown option '--json-schema'", true},
		{"codex exited with an error (exit status: 2): error: unexpected argument '--output-schema' found", true},
		{"claude exited with an error (exit status: 1): Invalid API key", false},
		{"usage limit reached", false},
	}
	for _, tt := range tests {
		t.Run(tt.message, func(t *testing.T) {
			assert.Equal(t, tt.retried, rejectedTheSchemaFlag(errors.New(tt.message)))
		})
	}
}
