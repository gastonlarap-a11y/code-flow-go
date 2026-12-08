package terminal

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWholeRunes(t *testing.T) {
	line := "─"  // three bytes: E2 94 80
	emoji := "🙂" // four bytes: F0 9F 99 82
	tests := []struct {
		name               string
		read               string
		wantComplete, tail string
	}{
		{name: "empty", read: ""},
		{name: "ascii", read: "abc", wantComplete: "abc"},
		{name: "a whole character", read: "a" + line, wantComplete: "a" + line},
		{name: "cut after its first byte", read: "a" + line[:1], wantComplete: "a", tail: line[:1]},
		{name: "cut after its second byte", read: "a" + line[:2], wantComplete: "a", tail: line[:2]},
		{name: "only the start of a character", read: line[:2], tail: line[:2]},
		{name: "four bytes cut after three", read: "a" + emoji[:3], wantComplete: "a", tail: emoji[:3]},
		{name: "a whole four-byte character", read: emoji, wantComplete: emoji},
		// Bytes that can never complete a character stay for the decoder to replace.
		{name: "a stray continuation byte", read: "a\x94", wantComplete: "a\x94"},
		{name: "an invalid byte", read: "a\xff", wantComplete: "a\xff"},
		{name: "a lead byte followed by ascii", read: "\xe2a", wantComplete: "\xe2a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			complete, tail := wholeRunes([]byte(tt.read))
			assert.Equal(t, tt.wantComplete, string(complete))
			assert.Equal(t, tt.tail, string(tail))
		})
	}
}
