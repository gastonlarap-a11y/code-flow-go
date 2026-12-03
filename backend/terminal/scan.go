package terminal

import (
	"net/url"
	"strconv"
	"strings"
)

// signal is one thing the scanner recognised in a session's output (AGT-003).
type signal struct {
	kind signalKind
	// text is the title (signalTitle) or the directory (signalCwd).
	text string
	// exitCode is set for signalCommandDone when the shell reported one.
	exitCode *int
}

type signalKind uint8

const (
	// signalBell is a BEL outside any escape sequence: the terminal's oldest way to ask for the
	// user, and what most CLIs ring when they stop for input.
	signalBell signalKind = iota + 1
	// signalNotify is OSC 9 or OSC 777;notify — a program asking for a desktop notification.
	signalNotify
	signalTitle
	signalCwd
	// The OSC 133 marks the shell integration prints (FinalTerm's semantic prompts).
	signalPromptStart
	signalCommandStart
	signalCommandDone
)

// maxOSCBytes caps one OSC sequence. Titles and paths are short; anything longer is either
// garbage or an inline image (OSC 1337), and is skipped rather than buffered without limit.
const maxOSCBytes = 4096

type scanState uint8

const (
	scanGround       scanState = iota
	scanEscape                 // saw ESC, possibly followed by intermediates (ESC ( B)
	scanCSI                    // inside ESC [ … up to its final byte
	scanOSC                    // inside ESC ] … collecting the payload
	scanOSCEscape              // saw ESC inside an OSC: the start of the ST terminator, ESC \
	scanString                 // inside DCS, SOS, PM or APC: skipped up to ST
	scanStringEscape           // saw ESC inside one of those
)

// scanner finds the few escape sequences that say what a session is doing.
//
// A byte-at-a-time state machine rather than a regular expression: it runs on every byte an agent
// prints, sequences arrive split across reads, and the common path — plain text and CSI colour
// codes — does nothing but compare one byte and move on. It allocates only when an OSC completes.
//
// Everything it does not recognise passes through untouched: it reads the stream, it never edits
// it. xterm.js in the renderer still interprets every byte itself.
type scanner struct {
	state    scanState
	osc      []byte
	overflow bool
}

// feed scans one chunk, calls emit for each signal in stream order, and reports whether the chunk
// printed anything — a character outside every escape sequence.
//
// That last answer is what "the session is busy" means (AGT-004). A program at rest may still
// write: Claude Code, waiting for input, asks for the cursor position (CSI ? 6 n) five times a
// second, and a session that counted those bytes as activity would never go quiet. Escape sequences
// alone — queries, cursor moves, mode switches — are not work being shown; a spinner is, because
// it prints its glyphs.
func (s *scanner) feed(chunk string, emit func(signal)) (printed bool) {
	for i := 0; i < len(chunk); i++ {
		b := chunk[i]
		switch s.state {
		case scanGround:
			switch {
			case b == 0x1b:
				s.state = scanEscape
			case b == 0x07:
				emit(signal{kind: signalBell})
			case b == '\n' || (b >= 0x20 && b != 0x7f):
				// Bytes from 0x80 are UTF-8, so a non-ASCII glyph counts as printed too.
				printed = true
			}
		case scanEscape:
			switch {
			case b == ']':
				s.state = scanOSC
				s.osc = s.osc[:0]
				s.overflow = false
			case b == '[':
				s.state = scanCSI
			case b == 'P' || b == 'X' || b == '^' || b == '_':
				s.state = scanString
			case b >= 0x20 && b <= 0x2f:
				// An intermediate (ESC ( B selects a charset): the final byte is still to come.
			default:
				// The final byte of a two-character sequence (ESC 7, ESC =, ESC M …).
				s.state = scanGround
			}
		case scanCSI:
			// Parameters and intermediates run 0x20–0x3F; the final byte is 0x40–0x7E.
			if b >= 0x40 && b <= 0x7e {
				s.state = scanGround
			} else if b == 0x1b {
				s.state = scanEscape
			}
		case scanString:
			switch b {
			case 0x07:
				s.state = scanGround
			case 0x1b:
				s.state = scanStringEscape
			}
		case scanStringEscape:
			if b == '\\' {
				s.state = scanGround
			} else {
				s.state = scanString
			}
		case scanOSC:
			switch b {
			case 0x07:
				s.finishOSC(emit)
			case 0x1b:
				s.state = scanOSCEscape
			default:
				if len(s.osc) < maxOSCBytes {
					s.osc = append(s.osc, b)
				} else {
					s.overflow = true
				}
			}
		case scanOSCEscape:
			if b == '\\' {
				s.finishOSC(emit)
			} else {
				// A bare ESC aborts the OSC; this byte starts whatever comes next.
				s.state = scanEscape
				i--
			}
		}
	}
	return printed
}

func (s *scanner) finishOSC(emit func(signal)) {
	s.state = scanGround
	if s.overflow {
		return
	}
	code, rest, _ := strings.Cut(string(s.osc), ";")
	switch code {
	case "0", "2":
		emit(signal{kind: signalTitle, text: rest})
	case "7":
		if dir, ok := cwdFromOSC7(rest); ok {
			emit(signal{kind: signalCwd, text: dir})
		}
	case "9":
		// OSC 9;4;… is ConEmu's progress report, which Windows Terminal and several CLIs emit
		// while working. It is the opposite of asking for the user.
		if !strings.HasPrefix(rest, "4;") {
			emit(signal{kind: signalNotify})
		}
	case "777":
		if strings.HasPrefix(rest, "notify;") {
			emit(signal{kind: signalNotify})
		}
	case "133":
		mark, params, _ := strings.Cut(rest, ";")
		switch mark {
		case "A":
			emit(signal{kind: signalPromptStart})
		case "C":
			emit(signal{kind: signalCommandStart})
		case "D":
			done := signal{kind: signalCommandDone}
			if code, err := strconv.Atoi(params); err == nil {
				done.exitCode = &code
			}
			emit(done)
		}
	}
}

// cwdFromOSC7 reads `file://host/path`, the form every shell integration uses.
func cwdFromOSC7(payload string) (string, bool) {
	parsed, err := url.Parse(payload)
	if err != nil || parsed.Scheme != "file" || parsed.Path == "" {
		return "", false
	}
	path := parsed.Path
	// Git Bash on Windows reports `file://host/C:/Users/…`; the leading slash is not part of it.
	if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return path, true
}
