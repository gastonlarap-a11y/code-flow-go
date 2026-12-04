package ai_test

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
)

// routedEngine answers each request by what it was sent: reviewers of one review run side by side,
// so the order they arrive in means nothing.
type routedEngine struct {
	mu       sync.Mutex
	received []string
}

func (e *routedEngine) requests() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), e.received...)
}

// routedOperations builds operations over an engine that answers with route(request body). An
// empty answer is a failed request.
func routedOperations(t *testing.T, extra settings, route func(body string) string) (ai.Operations, *routedEngine) {
	t.Helper()
	engine := &routedEngine{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		engine.mu.Lock()
		engine.received = append(engine.received, string(body))
		engine.mu.Unlock()

		reply := route(string(body))
		if reply == "" {
			http.Error(w, "model unavailable", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"message":{"role":"assistant","content":` + jsonString(reply) + `}}`))
	}))
	t.Cleanup(server.Close)

	rows := settings{
		"ai_provider":         "ollama",
		"ollama_model":        "llama3.2",
		"ollama_binary_path":  server.URL,
		"review_verification": "off",
	}
	maps.Copy(rows, extra)
	return ai.NewOperations(ai.NewRouter(rows), nil, server.Client(), nil), engine
}

func partAnswer(reviewed, category, file string, line int, evidence string) string {
	return `{"reviewed":` + jsonString(reviewed) + `,"findings":[` +
		`{"severity":"Mayor","type":"Bug","category":` + jsonString(category) + `,"title":"t",` +
		`"file":` + jsonString(file) + `,"line_start":` + strconv.Itoa(line) + `,"line_end":` + strconv.Itoa(line) + `,` +
		`"why":"w","suggestion":"s","example":null,"evidence":` + jsonString(evidence) + `,"confidence":85}],` +
		`"good":[],"notes":[]}`
}

const noFindings = `{"reviewed":"Nada entre archivos.","findings":[],"good":[],"notes":[]}`

func sourceOf(lines ...string) findings.SourceFile {
	file := findings.SourceFile{Lines: make([]findings.SourceLine, 0, len(lines)), Removed: []string{}}
	for i, text := range lines {
		file.Lines = append(file.Lines, findings.SourceLine{Number: i + 1, Text: text})
	}
	file.Changed = []findings.LineRange{{Start: 1, End: len(lines)}}
	return file
}

func partsRequest() ai.ReviewRequest {
	request := reviewRequest
	request.Diff = "WHOLE-CHANGE, which a review in parts does not send"
	request.Outline = "a.go\n  func A()\n    used in: c.go:9"
	request.Sources = findings.Sources{
		"a.go": sourceOf("func A() {", "  return nil.x", "}"),
		"b.go": sourceOf("func B() {", "  go leak()", "}"),
	}
	request.Parts = []ai.ReviewPart{
		{Label: "a (1 archivo)", Files: []string{"a.go"}, Diff: "DIFF-OF-PART-A"},
		{Label: "b (1 archivo)", Files: []string{"b.go"}, Diff: "DIFF-OF-PART-B"},
	}
	return request
}

// REVIEW-050
func TestALargeReviewIsReadInPartsAndSettledAsOne(t *testing.T) {
	operations, engine := routedOperations(t, nil, func(body string) string {
		switch {
		case strings.Contains(body, "DIFF-OF-PART-A"):
			return partAnswer("1 archivo.", "null-dereference", "a.go", 2, "return nil.x")
		case strings.Contains(body, "DIFF-OF-PART-B"):
			return partAnswer("1 archivo.", "goroutine-leak", "b.go", 2, "go leak()")
		case strings.Contains(body, "CHANGED DECLARATIONS:"):
			// The cross-file reviewer sees the first part's finding too, and rates it graver.
			return strings.Replace(partAnswer("2 usos.", "null-dereference", "a.go", 2, "return nil.x"),
				`"Mayor"`, `"Crítico"`, 1)
		}
		return ""
	})

	result, err := operations.Review(t.Context(), "run-1", partsRequest())
	require.NoError(t, err)

	requests := engine.requests()
	require.Len(t, requests, 3, "one reviewer per part and one across them")
	for _, body := range requests {
		assert.False(t, strings.Contains(body, "WHOLE-CHANGE"), "no reviewer is sent the whole change")
	}

	parsed := review.ParseFindings(result.Text)
	require.Len(t, parsed, 2, "the finding two reviewers saw is reported once")
	assert.Equal(t, "null-dereference", parsed[0].Categoria)
	assert.Equal(t, "critical", parsed[0].Severity, "and the graver copy is the one kept")
	assert.Equal(t, "goroutine-leak", parsed[1].Categoria)
}

func TestEachReviewerIsToldItsOwnFilesAndOnlyThose(t *testing.T) {
	operations, engine := routedOperations(t, nil, func(string) string { return noFindings })

	_, err := operations.Review(t.Context(), "run-1", partsRequest())
	require.NoError(t, err)

	var partA, crossFile string
	for _, body := range engine.requests() {
		switch {
		case strings.Contains(body, "DIFF-OF-PART-A"):
			partA = body
		case strings.Contains(body, "You review how the parts"):
			crossFile = body
		}
	}
	require.NotEmpty(t, partA)
	assert.Contains(t, partA, "part 1 of 2")
	assert.Contains(t, partA, "- a.go")
	assert.NotContains(t, partA, "- b.go")
	assert.NotContains(t, partA, "CHANGED DECLARATIONS", "the outline is the cross-file reviewer's")
	assert.Contains(t, partA, "is not yours to report", "and so is what its files break elsewhere")
	assert.NotContains(t, partA, "{{", "every placeholder of its directive is filled")

	require.NotEmpty(t, crossFile)
	assert.Contains(t, crossFile, "- a.go")
	assert.Contains(t, crossFile, "- b.go")
	assert.Contains(t, crossFile, "used in: c.go:9")
	assert.NotContains(t, crossFile, "DIFF-OF-PART", "and it is never sent a diff")
	assert.NotContains(t, crossFile, "{{", "every placeholder of its brief is filled")
}

func TestAPartThatFailsIsNamedAndTheReviewStandsOnTheRest(t *testing.T) {
	operations, _ := routedOperations(t, nil, func(body string) string {
		switch {
		case strings.Contains(body, "DIFF-OF-PART-A"):
			return ""
		case strings.Contains(body, "DIFF-OF-PART-B"):
			return partAnswer("1 archivo.", "goroutine-leak", "b.go", 2, "go leak()")
		}
		return noFindings
	})

	result, err := operations.Review(t.Context(), "run-1", partsRequest())
	require.NoError(t, err)

	assert.Len(t, review.ParseFindings(result.Text), 1)
	assert.Contains(t, result.Text, "La parte «a (1 archivo)» no se pudo revisar")
}

func TestAReviewNobodyReadIsAnError(t *testing.T) {
	operations, _ := routedOperations(t, nil, func(body string) string {
		if strings.Contains(body, "CHANGED DECLARATIONS:") {
			return noFindings
		}
		return ""
	})

	_, err := operations.Review(t.Context(), "run-1", partsRequest())
	require.Error(t, err, "the cross-file pass alone is not a review of the change")
}

func TestWithNoOutlineThereIsNoCrossFilePass(t *testing.T) {
	operations, engine := routedOperations(t, nil, func(string) string { return noFindings })
	request := partsRequest()
	request.Outline = ""

	_, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)
	requests := engine.requests()
	require.Len(t, requests, 2)
	for _, body := range requests {
		assert.Contains(t, body, "Nobody reads across the parts", "so what a part breaks elsewhere is its own reviewer's to report")
	}
}

func TestEachReviewerAnswersForTheEarlierFindingsInItsOwnFiles(t *testing.T) {
	operations, engine := routedOperations(t, nil, func(body string) string {
		if strings.Contains(body, "DIFF-OF-PART-A") {
			return `{"reviewed":"1 archivo.","findings":[],"good":[],"notes":[],` +
				`"previous":[{"id":"F-001","status":"resolved","reason":"ya se comprueba"}]}`
		}
		return noFindings
	})
	request := partsRequest()
	request.Outline = ""
	request.Earlier = []findings.Earlier{{ID: "F-001", Category: "null-dereference", File: "a.go", Lines: "2", Title: "t"}}

	result, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)

	require.Contains(t, result.Previous, "F-001")
	assert.Equal(t, findings.StatusResolved, result.Previous["F-001"].Status)
	for _, body := range engine.requests() {
		asked := strings.Contains(body, "PREVIOUS FINDINGS STILL OPEN")
		assert.Equal(t, strings.Contains(body, "DIFF-OF-PART-A"), asked, "only the reviewer of a.go is asked about it")
	}
}

func TestAStandardWithItsOwnFormatIsReviewedInOnePass(t *testing.T) {
	operations, engine := routedOperations(t, nil, func(string) string { return "📈 CALIDAD: …" })
	request := partsRequest()
	request.Template = "Mi estándar.\n📈 CALIDAD: Fiabilidad=…"

	_, err := operations.Review(t.Context(), "run-1", request)
	require.NoError(t, err)
	requests := engine.requests()
	require.Len(t, requests, 1)
	assert.True(t, strings.Contains(requests[0], "WHOLE-CHANGE"))
}
