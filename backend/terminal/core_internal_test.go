package terminal

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRing(t *testing.T) {
	tests := []struct {
		name     string
		capacity int
		writes   []string
		want     string
	}{
		{name: "empty", capacity: 8, want: ""},
		{name: "under capacity", capacity: 8, writes: []string{"ab", "cd"}, want: "abcd"},
		{name: "exactly full", capacity: 4, writes: []string{"ab", "cd"}, want: "abcd"},
		// Wrapped: the oldest bytes go, and so does the partial line they leave behind.
		{name: "wraps and drops the partial line", capacity: 8, writes: []string{"one\ntwo\n", "three"}, want: "three"},
		{name: "wraps across the end of the buffer", capacity: 8, writes: []string{"abcdef", "g\nhi"}, want: "hi"},
		{name: "a write larger than the buffer keeps its tail", capacity: 4, writes: []string{"0123456\n89"}, want: "89"},
		{name: "wrapped with no newline keeps everything", capacity: 4, writes: []string{"abcdef"}, want: "cdef"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRing(tt.capacity)
			total := 0
			for _, w := range tt.writes {
				r.write(w)
				total += len(w)
			}
			got, end := r.snapshot()
			assert.Equal(t, tt.want, string(got))
			assert.Equal(t, int64(total), end, "the offset counts every byte ever written")
		})
	}
}

func collect(chunks ...string) []signal {
	var s scanner
	var out []signal
	for _, c := range chunks {
		s.feed(c, func(sig signal) { out = append(out, sig) })
	}
	return out
}

func TestScanner(t *testing.T) {
	three := 3
	tests := []struct {
		name   string
		chunks []string
		want   []signal
	}{
		{name: "plain text and colour codes say nothing", chunks: []string{"hello \x1b[31mred\x1b[0m\n"}},
		{name: "a bell", chunks: []string{"done\x07"}, want: []signal{{kind: signalBell}}},
		{name: "title with BEL", chunks: []string{"\x1b]0;claude: fixing tests\x07"}, want: []signal{{kind: signalTitle, text: "claude: fixing tests"}}},
		{name: "title with ST", chunks: []string{"\x1b]2;build\x1b\\"}, want: []signal{{kind: signalTitle, text: "build"}}},
		{name: "a BEL ending an OSC is not a bell", chunks: []string{"\x1b]2;x\x07"}, want: []signal{{kind: signalTitle, text: "x"}}},
		{name: "OSC 7 directory", chunks: []string{"\x1b]7;file://mac/Users/me/code\x07"}, want: []signal{{kind: signalCwd, text: "/Users/me/code"}}},
		{name: "OSC 7 from Git Bash", chunks: []string{"\x1b]7;file://pc/C:/work\x07"}, want: []signal{{kind: signalCwd, text: "C:/work"}}},
		{name: "OSC 9 notification", chunks: []string{"\x1b]9;Claude needs your input\x07"}, want: []signal{{kind: signalNotify}}},
		{name: "OSC 9;4 progress is not a notification", chunks: []string{"\x1b]9;4;1;50\x07"}},
		{name: "OSC 777 notification", chunks: []string{"\x1b]777;notify;Codex;done\x07"}, want: []signal{{kind: signalNotify}}},
		{
			name:   "a whole command block",
			chunks: []string{"\x1b]133;A\x07$ false\x1b]133;C\x07\x1b]133;D;3\x07"},
			want:   []signal{{kind: signalPromptStart}, {kind: signalCommandStart}, {kind: signalCommandDone, exitCode: &three}},
		},
		{name: "D without a code", chunks: []string{"\x1b]133;D\x07"}, want: []signal{{kind: signalCommandDone}}},
		{
			name:   "a sequence split across reads, at every boundary",
			chunks: []string{"\x1b", "]13", "3;D;", "3\x1b", "\\"},
			want:   []signal{{kind: signalCommandDone, exitCode: &three}},
		},
		{name: "an oversized OSC is skipped", chunks: []string{"\x1b]0;" + strings.Repeat("x", maxOSCBytes+10) + "\x07"}},
		{name: "unknown OSCs pass", chunks: []string{"\x1b]1337;File=abc\x07\x1b]633;E;ls\x07"}},
		{
			name:   "an ESC that aborts an OSC starts the next sequence",
			chunks: []string{"\x1b]0;tit\x1b]0;le\x07"},
			want:   []signal{{kind: signalTitle, text: "le"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, collect(tt.chunks...))
		})
	}
}

func TestTracker(t *testing.T) {
	now := time.UnixMilli(1_000_000)

	t.Run("a shell goes running then idle", func(t *testing.T) {
		tr := newTracker("id", "/w", "", false, now)
		assert.Equal(t, StateIdle, tr.status.State)
		changedNow, printed := tr.output("$ ", now)
		assert.True(t, changedNow)
		assert.True(t, printed)
		assert.Equal(t, StateRunning, tr.status.State)
		changedNow, _ = tr.output("more", now)
		assert.False(t, changedNow, "same state, nothing to publish")
		assert.True(t, tr.silence())
		assert.Equal(t, StateIdle, tr.status.State)
	})

	t.Run("a command session goes quiet as waiting for input", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.output("thinking…", now)
		tr.silence()
		assert.Equal(t, StateWaitingInput, tr.status.State)
	})

	t.Run("the integration's marks override the guess", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", true, now)
		tr.output("\x1b]133;D;0\x07\x1b]133;A\x07$ ", now)
		tr.silence()
		assert.Equal(t, StateIdle, tr.status.State, "the agent exited back to the prompt")
		require.NotNil(t, tr.status.ExitCode)
		assert.Equal(t, 0, *tr.status.ExitCode)

		tr.output("\x1b]133;C\x07", now)
		assert.Nil(t, tr.status.ExitCode, "a new command clears the last one's code")
	})

	t.Run("attention outranks running and clears on input", func(t *testing.T) {
		tr := newTracker("id", "/w", "claude", false, now)
		tr.output("waiting\x07", now)
		assert.Equal(t, StateAttention, tr.status.State)
		tr.output("still printing", now)
		assert.Equal(t, StateAttention, tr.status.State, "only the user answers attention")
		assert.True(t, tr.input())
		assert.Equal(t, StateRunning, tr.status.State)
		assert.False(t, tr.input(), "nothing to clear the second time")
	})

	t.Run("exited is final", func(t *testing.T) {
		tr := newTracker("id", "/w", "", false, now)
		tr.output("\x07", now)
		tr.exit()
		assert.Equal(t, StateExited, tr.status.State)
	})

	t.Run("a title change is published, an output time alone is not", func(t *testing.T) {
		tr := newTracker("id", "/w", "", false, now)
		tr.output("x", now)
		changedNow, _ := tr.output("y", now.Add(time.Second))
		assert.False(t, changedNow)
		changedNow, _ = tr.output("\x1b]0;new title\x07", now)
		assert.True(t, changedNow)
		assert.Equal(t, "new title", tr.status.Title)
	})

	t.Run("a program asking for the cursor while it waits is not busy", func(t *testing.T) {
		// Claude Code at rest writes CSI ? 6 n five times a second; measured, 2026-12-03.
		tr := newTracker("id", "/w", "claude", false, now)
		tr.output("> Try \"fix lint errors\"", now)
		tr.silence()
		require.Equal(t, StateWaitingInput, tr.status.State)

		changedNow, printed := tr.output("\x1b[?6n\x1b[?6n", now.Add(time.Second))
		assert.False(t, printed)
		assert.False(t, changedNow)
		assert.Equal(t, StateWaitingInput, tr.status.State)
		assert.Equal(t, now.UnixMilli(), tr.status.LastOutputAt, "the last output is the last printed one")

		_, printed = tr.output("\x1b[2K\x1b[1G⠋ Thinking", now.Add(2*time.Second))
		assert.True(t, printed, "a spinner prints its glyphs")
		assert.Equal(t, StateRunning, tr.status.State)
	})
}

func TestScannerTellsPrintedOutputFromControl(t *testing.T) {
	tests := []struct {
		name    string
		chunks  []string
		printed bool
	}{
		{name: "text", chunks: []string{"hi"}, printed: true},
		{name: "a newline alone", chunks: []string{"\n"}, printed: true},
		{name: "a non-ASCII glyph", chunks: []string{"⠋"}, printed: true},
		{name: "cursor queries", chunks: []string{"\x1b[?6n\x1b[6n"}},
		{name: "cursor moves and modes", chunks: []string{"\x1b[H\x1b[2J\x1b[?25l\x1b[?2004h\r"}},
		{name: "a CSI split across reads", chunks: []string{"\x1b[", "?6", "n"}},
		{name: "a charset selection and keypad mode", chunks: []string{"\x1b(B\x1b=\x1b>"}},
		{name: "an OSC title", chunks: []string{"\x1b]0;title\x07"}},
		{name: "a DCS query", chunks: []string{"\x1bP+q544e\x1b\\"}},
		{name: "text after a CSI", chunks: []string{"\x1b[31mred"}, printed: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var s scanner
			printed := false
			for _, c := range tt.chunks {
				if s.feed(c, func(signal) {}) {
					printed = true
				}
			}
			assert.Equal(t, tt.printed, printed)
		})
	}
}

func TestCoalesce(t *testing.T) {
	t.Run("a short read goes out alone, at once", func(t *testing.T) {
		output := make(chan chunk, 4)
		data, closed := coalesce(chunk{data: "a"}, output, coalesceWait)
		assert.Equal(t, "a", data)
		assert.False(t, closed)
	})

	t.Run("what is already queued is joined, in order", func(t *testing.T) {
		output := make(chan chunk, 4)
		output <- chunk{data: "b"}
		output <- chunk{data: "c"}
		data, _ := coalesce(chunk{data: "a"}, output, coalesceWait)
		assert.Equal(t, "abc", data)
	})

	t.Run("after a full read it waits for the rest", func(t *testing.T) {
		// The wait is generous so a loaded machine cannot fire it before the tail is sent; the
		// call still returns as soon as the tail, a short read, arrives.
		output := make(chan chunk, 4)
		time.AfterFunc(time.Millisecond, func() { output <- chunk{data: "tail"} })
		data, closed := coalesce(chunk{data: "head", full: true}, output, 10*time.Second)
		assert.Equal(t, "headtail", data)
		assert.False(t, closed)
	})

	t.Run("after a full read it gives up when nothing more comes", func(t *testing.T) {
		output := make(chan chunk, 4)
		data, closed := coalesce(chunk{data: "head", full: true}, output, coalesceWait)
		assert.Equal(t, "head", data)
		assert.False(t, closed)
	})

	t.Run("a closed channel is reported after its data", func(t *testing.T) {
		output := make(chan chunk, 4)
		output <- chunk{data: "last"}
		close(output)
		data, closed := coalesce(chunk{data: "x", full: true}, output, coalesceWait)
		assert.Equal(t, "xlast", data)
		assert.True(t, closed)
	})

	t.Run("a batch stops at its cap", func(t *testing.T) {
		output := make(chan chunk, 64)
		piece := strings.Repeat("z", readBufferBytes)
		for range 40 {
			output <- chunk{data: piece, full: true}
		}
		data, _ := coalesce(chunk{data: piece, full: true}, output, coalesceWait)
		assert.Equal(t, maxBatchBytes, len(data))
		assert.NotEmpty(t, output, "the rest waits for the next batch")
	})
}

func BenchmarkScanner(b *testing.B) {
	// An agent's typical output: colour-coded text with the odd title update.
	line := "\x1b[32m✔\x1b[0m Edited \x1b[1mbackend/terminal/registry.go\x1b[0m (+12 −3)\r\n"
	payload := strings.Repeat(line, 4096/len(line)) + "\x1b]0;claude\x07"
	var s scanner
	emit := func(signal) {}
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	for b.Loop() {
		s.feed(payload, emit)
	}
}

func BenchmarkRingWrite(b *testing.B) {
	r := newRing(scrollbackBytes)
	payload := strings.Repeat("x", 4096)
	b.SetBytes(int64(len(payload)))
	b.ReportAllocs()
	for b.Loop() {
		r.write(payload)
	}
}
