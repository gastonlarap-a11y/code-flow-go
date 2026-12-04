package review_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/findings"
	"github.com/gastonlarap-a11y/code-flow/backend/git"
	"github.com/gastonlarap-a11y/code-flow/backend/review"
)

// REVIEW-044: what a review finds in the change by reading it, without a model.

// The credential-shaped strings are assembled at run time so that this file never holds one: a
// scanner — this one included — reading the test would otherwise report it.
var (
	awsKey      = "AKIA" + strings.Repeat("Q", 16)
	gitHubToken = "ghp_" + strings.Repeat("a1B2", 9)
	privateKey  = "-----BEGIN " + "RSA PRIVATE KEY-----"
)

// added is the diff of one new or modified file whose every listed line was added.
func added(path string, lines ...string) string {
	diff := &strings.Builder{}
	fmt.Fprintf(diff, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n@@ -1,1 +1,%d @@\n context\n", path, path, path, path, len(lines)+1)
	for _, line := range lines {
		fmt.Fprintf(diff, "+%s\n", line)
	}
	return diff.String()
}

func newFile(path string, lines ...string) string {
	diff := &strings.Builder{}
	fmt.Fprintf(diff, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", path, path, path, len(lines))
	for _, line := range lines {
		fmt.Fprintf(diff, "+%s\n", line)
	}
	return diff.String()
}

func scan(diffs ...string) findings.Detected {
	return review.Prescan(git.ParseDiffText(strings.Join(diffs, "")))
}

func TestWhatTheScanReports(t *testing.T) {
	tests := []struct {
		name     string
		diff     string
		category string
		severity string
		line     int
	}{
		{"an AWS key", added("config/aws.go", `const key = "`+awsKey+`"`), "hardcoded-secret", "Blocker", 2},
		{"a GitHub token", added("deploy.sh", "export TOKEN="+gitHubToken), "hardcoded-secret", "Blocker", 2},
		{"a private key", added("keys/id.go", "var k = `"+privateKey), "hardcoded-secret", "Blocker", 2},
		{"a credential in a test is a hotspot, not a blocker", added("config/aws_test.go", `key := "`+awsKey+`"`), "hardcoded-secret", "Mayor", 2},
		{"a committed .env", newFile("services/api/.env.production", "DB_PASSWORD=x"), "committed-env-file", "Crítico", 0},
		{"a debugger statement", added("src/app.ts", "const a = 1;", "  debugger;"), "leftover-debug", "Menor", 3},
		{"a Python breakpoint", added("jobs/run.py", "    breakpoint()"), "leftover-debug", "Menor", 2},
		{"a dumped value in Go", added("backend/x.go", "\tspew.Dump(user)"), "leftover-debug", "Menor", 2},
		{"a focused test", added("src/app.test.ts", `  it.only("works", () => {`), "focused-test", "Mayor", 2},
		{"a focused suite", added("src/__tests__/app.js", `fdescribe("app", () => {`), "focused-test", "Mayor", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			detected := scan(tt.diff)

			require.Len(t, detected.Findings, 1)
			finding := detected.Findings[0]
			assert.Equal(t, tt.category, finding.Category)
			assert.Equal(t, tt.severity, finding.Severity)
			if tt.line == 0 {
				assert.Nil(t, finding.LineStart, "about the file, not a line of it")
			} else {
				require.NotNil(t, finding.LineStart)
				assert.Equal(t, tt.line, *finding.LineStart, "the file's own number")
			}
			assert.NotEmpty(t, finding.Why)
			assert.NotEmpty(t, finding.Suggestion)
		})
	}
}

func TestWhatTheScanLeavesAlone(t *testing.T) {
	removed := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,1 @@\n context\n-const key = \"" + awsKey + "\"\n"
	untouched := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,3 @@\n const key = \"" + awsKey + "\"\n+var x = 1\n"

	tests := map[string]string{
		"a secret this change removes":               removed,
		"a secret that was already there":            untouched,
		"a variable merely named like one":           added("a.go", `password := os.Getenv("DB_PASSWORD")`),
		"a key too short to be one":                  added("a.go", `id := "AKIA1234"`),
		"the .env that is meant to be committed":     newFile(".env.example", "DB_PASSWORD="),
		"an .env that was already tracked":           added(".env", "DEBUG=1"),
		"a vendored file":                            added("vendor/lib/x.go", "\tspew.Dump(x)"),
		"a lock file":                                added("pnpm-lock.yaml", "  "+gitHubToken),
		"the word debugger in a sentence":            added("src/app.ts", `log("attach a debugger; then retry");`),
		"a debug statement of another language":      added("docs/notes.md", "debugger;"),
		"a dump inside a test, where it is harmless": added("backend/x_test.go", "\tspew.Dump(user)"),
		"only as an ordinary word":                   added("src/app.test.ts", `// runs only( when asked`),
		"a focused test outside a test file":         added("src/runner.ts", `registry.it.only("x")`),
	}
	for name, diff := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Empty(t, scan(diff).Findings)
		})
	}
}

// A review is posted on the pull request: repeating the secret there would leak it a second time.
func TestAFindingNeverRepeatsTheSecretItFound(t *testing.T) {
	detected := scan(added("config/aws.go", `const key = "`+awsKey+`"`))

	require.Len(t, detected.Findings, 1)
	finding := detected.Findings[0]
	for _, text := range []string{finding.Title, finding.Why, finding.Suggestion, finding.Evidence} {
		assert.NotContains(t, text, awsKey)
	}
	assert.Contains(t, finding.Why, "config/aws.go:2 contiene una clave de acceso de AWS")
}

func TestOneCarelessFileDoesNotBuryTheReview(t *testing.T) {
	lines := make([]string, 0, 8)
	for range 8 {
		lines = append(lines, "debugger;")
	}

	detected := scan(added("src/app.ts", lines...))

	assert.Len(t, detected.Findings, 5)
	assert.Equal(t, []string{"Hay 3 caso(s) más de `leftover-debug` en el cambio que no se listan uno a uno."}, detected.Notes)
}

func TestACleanChangeIsAnEmptyListNotANilOne(t *testing.T) {
	detected := scan(added("a.go", "var x = 1"))

	assert.NotNil(t, detected.Findings)
	assert.Empty(t, detected.Findings)
	assert.Empty(t, detected.Notes)
}

func TestTheScanRunsOnBothRoutes(t *testing.T) {
	t.Run("against a clone", func(t *testing.T) {
		reviewer := &fakeReviewer{reply: reviewReply}
		deps, _, repo := runPipeline(t, reviewer, &fakeFetcher{})
		commitFile(t, repo, "debug.ts", "debugger;\n")

		_, err := deps.Run(t.Context(), review.RunRequest{ProjectID: "p1", PRID: 7, JobID: "job-scan", Level: "completo"})
		require.NoError(t, err)

		detected := reviewer.last(t).Detected
		require.Len(t, detected.Findings, 1)
		assert.Equal(t, "debug.ts", detected.Findings[0].File)
	})

	t.Run("from a link", func(t *testing.T) {
		reviewer := &fakeReviewer{reply: reviewReply}
		deps, _, _ := runPipeline(t, reviewer, &fakeFetcher{})
		deps.Hosts.(*fakeHosts).host.(listingHost).diff = added("src/app.ts", "debugger;")

		_, err := deps.RunFromLink(t.Context(), review.LinkRunRequest{
			URL: "https://github.com/acme/widget/pull/7", JobID: "job-link-scan", Level: "completo", WorkspaceID: "w1",
		})
		require.NoError(t, err)
		assert.Len(t, reviewer.last(t).Detected.Findings, 1)
	})
}
