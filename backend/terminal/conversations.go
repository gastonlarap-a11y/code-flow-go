package terminal

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// A folder's past Claude conversations, to find one and resume it in a console (AGT-051). Claude
// Code keeps each as `<projects>/<folder>/<id>.jsonl`, one record a line (claudeHolds names the
// folder). What is read of a record was measured on the files Claude Code 2.1.348 wrote: an
// `ai-title` record's `aiTitle`, the title it gives the conversation and rewrites as it goes; a
// `user` record's `message.content`, a string or a list of parts, `isMeta` for what Claude added
// itself.

// Conversation is one past conversation of a folder.
type Conversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// FirstPrompt is the first thing the person asked, cut to conversationTextLimit.
	FirstPrompt string `json:"first_prompt"`
	// Prompts is how many things the person asked in it.
	Prompts int `json:"prompts"`
	// UpdatedAt is when it was last written to, in Unix milliseconds.
	UpdatedAt int64 `json:"updated_at"`
}

const (
	// conversationLimit is how many of a folder's conversations are listed, the latest first.
	conversationLimit = 200
	// conversationTextLimit is how many characters of a title or a prompt are kept.
	conversationTextLimit = 240
	// conversationLineLimit is the longest record read; a longer one (a pasted file, a tool's
	// output) is skipped — no title or prompt worth listing is that long.
	conversationLineLimit = 4 << 20
)

// Conversations lists cwd's conversations under projects, the latest first. Never nil.
func Conversations(projects, cwd string) []Conversation {
	out := make([]Conversation, 0, 16)
	if projects == "" || cwd == "" {
		return out
	}
	folders := []string{cwd}
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil && resolved != cwd {
		folders = append(folders, resolved)
	}
	type candidate struct {
		path    string
		id      string
		updated int64
	}
	seen := map[string]bool{}
	candidates := make([]candidate, 0, 16)
	for _, folder := range folders {
		dir := filepath.Join(projects, claudeSlugOther.ReplaceAllString(folder, "-"))
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			id, isTranscript := strings.CutSuffix(entry.Name(), ".jsonl")
			if !isTranscript || entry.IsDir() || !claudeSessionID.MatchString(id) || seen[id] {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			seen[id] = true
			candidates = append(candidates, candidate{filepath.Join(dir, entry.Name()), id, info.ModTime().UnixMilli()})
		}
	}
	slices.SortFunc(candidates, func(a, b candidate) int { return int(b.updated - a.updated) })
	for _, c := range candidates {
		if len(out) == conversationLimit {
			break
		}
		conversation, ok := readConversation(c.path)
		if !ok {
			continue
		}
		conversation.ID, conversation.UpdatedAt = c.id, c.updated
		out = append(out, conversation)
	}
	return out
}

// readConversation reads a transcript's title and the person's prompts; false when it holds none —
// a console opened and closed without a word.
func readConversation(path string) (Conversation, bool) {
	file, err := os.Open(path) //nolint:gosec // G304: a transcript Conversations just listed
	if err != nil {
		return Conversation{}, false
	}
	defer func() { _ = file.Close() }()

	var out Conversation
	reader := bufio.NewReaderSize(file, 64<<10)
	for {
		line, tooLong, readErr := readRecord(reader)
		if readErr != nil {
			break
		}
		if tooLong {
			continue
		}
		switch {
		case bytes.Contains(line, []byte(`"type":"ai-title"`)):
			var record struct {
				Title string `json:"aiTitle"`
			}
			if json.Unmarshal(line, &record) == nil && strings.TrimSpace(record.Title) != "" {
				out.Title = clip(record.Title)
			}
		case bytes.Contains(line, []byte(`"type":"user"`)):
			if prompt := personPrompt(line); prompt != "" {
				out.Prompts++
				if out.FirstPrompt == "" {
					out.FirstPrompt = clip(prompt)
				}
			}
		}
	}
	if out.Prompts == 0 {
		return Conversation{}, false
	}
	if out.Title == "" {
		out.Title = out.FirstPrompt
	}
	return out, true
}

// readRecord reads one line; tooLong when it passed conversationLineLimit and was skipped.
func readRecord(reader *bufio.Reader) (line []byte, tooLong bool, err error) {
	var buffer []byte
	for {
		chunk, isPrefix, readErr := reader.ReadLine()
		if readErr != nil {
			return nil, false, readErr
		}
		if !tooLong {
			buffer = append(buffer, chunk...)
			if len(buffer) > conversationLineLimit {
				tooLong, buffer = true, nil
			}
		}
		if !isPrefix {
			return buffer, tooLong, nil
		}
	}
}

// personPrompt is what the person typed in a `user` record; "" for one Claude added itself — a
// tool's result, a command's output, a reminder.
func personPrompt(line []byte) string {
	var record struct {
		Type      string `json:"type"`
		Meta      bool   `json:"isMeta"`
		Sidechain bool   `json:"isSidechain"`
		Message   struct {
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &record) != nil || record.Type != "user" || record.Meta || record.Sidechain {
		return ""
	}
	var text string
	if json.Unmarshal(record.Message.Content, &text) != nil {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(record.Message.Content, &parts) != nil {
			return ""
		}
		for _, part := range parts {
			if part.Type == "tool_result" {
				return ""
			}
			if part.Type == "text" && text == "" {
				text = part.Text
			}
		}
	}
	text = strings.TrimSpace(text)
	for _, added := range []string{"<command-", "<local-command", "Caveat:", "<system-reminder>"} {
		if strings.HasPrefix(text, added) {
			return ""
		}
	}
	return text
}

// clip keeps a text's first line, up to conversationTextLimit characters.
func clip(text string) string {
	text = strings.TrimSpace(text)
	if first, _, found := strings.Cut(text, "\n"); found {
		text = strings.TrimSpace(first)
	}
	if utf8.RuneCountInString(text) <= conversationTextLimit {
		return text
	}
	runes := []rune(text)
	return string(runes[:conversationTextLimit]) + "…"
}
