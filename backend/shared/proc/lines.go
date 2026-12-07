package proc

import (
	"bufio"
	"io"
	"iter"
	"strings"
)

// maxLineBytes caps one line of child output.
//
// bufio.Scanner's own default is 64 KiB and it *fails* past it, which turns a single long line —
// a minified bundle echoed by a build tool, a base64 blob — into "the installer stopped reporting
// progress" with no error anywhere. 1 MiB with an explicit truncation is the honest version: the
// line is cut, everything after it still arrives.
//
// Raising the scanner's limit alone is not that: past its limit a Scanner stops for good, the pipe
// is no longer read, and the child blocks on its own output. A `git diff` over a generated page
// with 1.1 MB on one line did exactly so, and the panel that asked for it loaded for ever. The cut
// is made by cutLongLines, before the scanner can run out of room.
const maxLineBytes = 1 << 20

// Lines reads a child process's output line by line.
//
// Three things it does that a bare Scanner does not:
//
//   - Decodes each line as lossy UTF-8, so a CLI writing in the system code page degrades to
//     replacement characters instead of producing JSON that fails to parse on the way to the
//     renderer.
//   - Strips a trailing \r, so a Windows child's output does not arrive with a stray carriage
//     return on every line.
//   - Never fails. A read error ends the sequence; the caller is streaming progress, and there is
//     nothing useful to do with the error that ending quietly does not already do.
func Lines(reader io.Reader) iter.Seq[string] {
	return scan(reader, bufio.ScanLines)
}

// ProgressLines reads output where a bare carriage return ends a line as well.
//
// It exists because `git clone` and `git fetch` redraw one line in place: "Receiving objects: 1%\r
// Receiving objects: 2%\r…", with no newline until the whole phase is over. Read with Lines, a
// minute of download arrives as a single enormous line at the end, which is the opposite of a
// progress report.
//
// The rule is .NET's StreamReader.ReadLine — \n, \r\n and a lone \r all terminate — because that is
// what 2.x's pump used and therefore what the progress log was shaped around.
//
// Deliberately **not** how Lines behaves: that one reassembles output for a parser, where inventing
// a line break inside a diff's content would corrupt it. Same input, two jobs.
func ProgressLines(reader io.Reader) iter.Seq[string] {
	return scan(reader, scanAnyLineBreak)
}

func scan(reader io.Reader, split bufio.SplitFunc) iter.Seq[string] {
	return func(yield func(string) bool) {
		scanner := bufio.NewScanner(reader)
		// One byte more than a line may hold, so a line of exactly the cap is seen with its
		// terminator and kept whole rather than cut and found to have had nothing left.
		scanner.Buffer(make([]byte, 0, 64*1024), maxLineBytes+1)
		scanner.Split(cutLongLines(split))

		for scanner.Scan() {
			line := strings.TrimSuffix(DecodeLossyUTF8(scanner.Bytes()), "\r")
			if !yield(line) {
				return
			}
		}
	}
}

// cutLongLines makes a splitter that never asks for more than maxLineBytes of one line.
//
// A line that long is yielded as its first maxLineBytes; the rest of it, up to and including its
// terminator, is read and dropped, so the line after it arrives as the next one. The line count is
// unchanged, which is what a diff's hunk arithmetic needs.
func cutLongLines(split bufio.SplitFunc) bufio.SplitFunc {
	// True between the cut of a long line and the terminator that ends it.
	dropping := false

	return func(data []byte, atEOF bool) (int, []byte, error) {
		advance, token, err := split(data, atEOF)
		if err != nil {
			return advance, token, err
		}

		if advance == 0 && token == nil {
			if len(data) < maxLineBytes {
				return 0, nil, nil // an ordinary request for more
			}

			keep := maxLineBytes
			// A carriage return at the cut may be this line's terminator, which only the next
			// byte decides. Left in place, the splitter decides it; taken, the line that follows
			// would be read as the tail of this one and dropped.
			if data[keep-1] == '\r' {
				keep--
			}
			if dropping {
				return keep, nil, nil
			}
			dropping = true
			return keep, data[:keep], nil
		}

		if dropping {
			dropping = false
			return advance, nil, nil // the tail of a line already yielded
		}
		if len(token) > maxLineBytes {
			token = token[:maxLineBytes]
		}
		return advance, token, nil
	}
}

// scanAnyLineBreak is a bufio.SplitFunc treating \n, \r\n and a lone \r as terminators.
func scanAnyLineBreak(data []byte, atEOF bool) (int, []byte, error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}

	for i, b := range data {
		if b == '\n' {
			return i + 1, data[:i], nil
		}
		if b != '\r' {
			continue
		}
		// A \r at the very end of what has been read so far is undecidable: the next byte may be
		// the \n that makes it one terminator rather than two. Ask for more unless there is no more.
		if i == len(data)-1 && !atEOF {
			break
		}
		if i+1 < len(data) && data[i+1] == '\n' {
			return i + 2, data[:i], nil
		}
		return i + 1, data[:i], nil
	}

	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}
