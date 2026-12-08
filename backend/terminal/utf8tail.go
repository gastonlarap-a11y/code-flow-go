package terminal

import (
	"os"
	"runtime"
	"unicode/utf8"
)

// wholeRunes splits a read of the PTY into what can be decoded now and the start of a character
// whose remaining bytes are still in the PTY. The tail is put in front of the next read, so a
// character landing across two reads arrives whole instead of as two or three replacement
// characters — which widened the line past what the program that drew it had counted, and a CLI's
// redraw then left copies of its prompt behind.
//
// Only a valid beginning of a character is held, and never more than three bytes: bytes that can
// never complete a character are left in place for the decoder to replace, as before.
func wholeRunes(read []byte) (complete, tail []byte) {
	for back := 1; back < utf8.UTFMax && back <= len(read); back++ {
		start := len(read) - back
		if !utf8.RuneStart(read[start]) {
			continue
		}
		if utf8.FullRune(read[start:]) || read[start] < utf8.RuneSelf {
			return read, nil
		}
		// A lead byte that declares more bytes than follow it: the rest is still in the PTY.
		return read[:start], read[start:]
	}
	return read, nil
}

// localeEnvironment is the locale a terminal is given when CodeFlow inherits none, which is what an
// app opened from the Dock gets. Without one the shell runs in the C locale: zsh pads a prompt line
// of `·` byte by byte, and programs print what is not ASCII as `?`. Only LC_CTYPE, the encoding —
// never the language of messages, dates or numbers — and never over a locale the user set.
func localeEnvironment() []string {
	for _, name := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if os.Getenv(name) != "" {
			return nil
		}
	}
	switch runtime.GOOS {
	case "darwin":
		return []string{"LC_CTYPE=UTF-8"}
	case "linux":
		return []string{"LC_CTYPE=C.UTF-8"}
	default:
		// Git Bash on Windows takes its encoding from its own configuration.
		return nil
	}
}
