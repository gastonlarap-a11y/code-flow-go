// Package userstory reads the user story a review is asked to keep in mind (24-user-story.md).
//
// A person pastes the address of the story before a review, and the review is told what it says.
// The review engines run without web tools, so the page is read here and its text handed over: an
// Azure Boards work item through the API with the organisation's saved PAT (STORY-001), anything
// else with one plain GET (STORY-002).
package userstory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/gastonlarap-a11y/code-flow/backend/providers"
)

const (
	// maxStoryChars caps what reaches the prompt, the same budget a work item's description had.
	maxStoryChars = 40_000
	// maxPageBytes is how much of a page is read. More is dropped, and the cut is said.
	maxPageBytes = 2 << 20
	// readTimeout bounds the whole read: a review waits on it before its model starts.
	readTimeout = 20 * time.Second
)

// Story is the user story as the review is told about it.
type Story struct {
	URL   string
	Title string
	Text  string
}

// Credentials hands over an organisation's PAT; the same one its pull requests are read with.
type Credentials interface {
	ADOPAT(org string) (string, error)
}

// Reader reads a story from its address.
type Reader struct {
	HTTP        *http.Client
	Credentials Credentials
}

// ErrNoADOPAT is a work item on an organisation with no saved PAT.
var ErrNoADOPAT = errors.New("no Azure DevOps PAT is saved for this organisation")

// Read reads the story at rawURL. A blank address is no story, not an error.
func (r Reader) Read(ctx context.Context, rawURL string) (*Story, error) {
	address := strings.TrimSpace(rawURL)
	if address == "" {
		return nil, nil //nolint:nilnil // no story asked for is the ordinary case
	}

	parsed, err := url.Parse(address)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("user story: %q is not an http or https address", address)
	}

	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	var story Story
	if item, ok := providers.ParseWorkItemLink(address); ok && item.Org != nil && item.Project != nil {
		story, err = r.readWorkItem(ctx, *item.Org, *item.Project, item.ID)
	} else {
		story, err = r.readPage(ctx, address)
	}
	if err != nil {
		return nil, fmt.Errorf("user story: reading %s: %w", address, err)
	}

	story.URL = address
	story.Text = capped(strings.TrimSpace(story.Text))
	if story.Text == "" {
		return nil, fmt.Errorf("user story: %s has no text to read", address)
	}
	return &story, nil
}

// readWorkItem reads an Azure Boards work item: its title, description and acceptance criteria
// (STORY-001).
func (r Reader) readWorkItem(ctx context.Context, org, project string, id int64) (Story, error) {
	if r.Credentials == nil {
		return Story{}, ErrNoADOPAT
	}
	pat, err := r.Credentials.ADOPAT(org)
	if errors.Is(err, providers.ErrNoCredential) || (err == nil && strings.TrimSpace(pat) == "") {
		return Story{}, ErrNoADOPAT
	}
	if err != nil {
		return Story{}, err
	}

	item, err := providers.NewAzureClient(r.HTTP, org, pat).GetWorkItem(ctx, project, id)
	if err != nil {
		return Story{}, err
	}

	title := item.Text("System.Title")
	text := &strings.Builder{}
	fmt.Fprintf(text, "%s %d: %s", firstSet(item.Text("System.WorkItemType"), "Work item"), item.ID, title)
	if state := item.Text("System.State"); state != "" {
		fmt.Fprintf(text, " (%s)", state)
	}
	text.WriteString("\n")
	// The criteria field is declared by many work-item types and filled on few: an empty box is
	// left out rather than handed over as a requirement (STORY-003).
	for _, field := range []struct{ name, heading string }{
		{"System.Description", "Description"},
		{"Microsoft.VSTS.Common.AcceptanceCriteria", "Acceptance criteria"},
	} {
		value := item.Text(field.name)
		if !HasSubstance(value) {
			continue
		}
		fmt.Fprintf(text, "\n## %s\n\n%s\n", field.heading, ToMarkdown(value))
	}
	return Story{Title: title, Text: text.String()}, nil
}

// readPage reads any other address with one GET and no credential (STORY-002).
func (r Reader) readPage(ctx context.Context, address string) (Story, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Story{}, err
	}
	request.Header.Set("Accept", "text/html, text/plain, text/markdown;q=0.9, */*;q=0.1")

	client := r.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	response, err := client.Do(request)
	if err != nil {
		return Story{}, err
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return Story{}, fmt.Errorf("the server answered %s; only a page that opens without signing in can be read", response.Status)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxPageBytes))
	if err != nil {
		return Story{}, err
	}

	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	switch {
	case mediaType == "text/html" || mediaType == "application/xhtml+xml":
		page := string(body)
		return Story{Title: pageTitle(page), Text: ToMarkdown(withoutNoise(page))}, nil
	case strings.HasPrefix(mediaType, "text/") || mediaType == "application/json" || mediaType == "":
		return Story{Text: string(body)}, nil
	default:
		return Story{}, fmt.Errorf("the page is %s, not text", mediaType)
	}
}

var (
	// noise is what a whole page carries that is not its text. The converter keeps only tags it
	// knows, so a script's or a stylesheet's body would otherwise reach the prompt as prose; and it
	// takes a tag to start at `<` and a letter, so a doctype or a comment would be kept as text.
	noise = regexp.MustCompile(`(?is)<(script|style|head|noscript|svg|template)\b.*?</(script|style|head|noscript|svg|template)\s*>|<!--.*?-->|<![a-z][^>]*>`)
	title = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title\s*>`)
)

func withoutNoise(page string) string { return noise.ReplaceAllString(page, "") }

func pageTitle(page string) string {
	match := title.FindStringSubmatch(page)
	if match == nil {
		return ""
	}
	return strings.Join(strings.Fields(StripTags(match[1])), " ")
}

// capped cuts the text at maxStoryChars and says how much was left out.
func capped(text string) string {
	runes := []rune(text)
	if len(runes) <= maxStoryChars {
		return text
	}
	return string(runes[:maxStoryChars]) +
		fmt.Sprintf("\n… (%d characters of the story were left out)", len(runes)-maxStoryChars)
}

func firstSet(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
