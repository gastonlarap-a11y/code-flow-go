package providers

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// What a pull request's CI says, on either host (REVIEW-054).
//
// A check is whatever the host runs against the pull request's head and reports a verdict for: a
// GitHub check run or commit status, an Azure Pipelines build. The two hosts model them nothing
// alike; what a reader needs from either is the same four things — its name, how it ended, where
// to open it, and, when it failed, what it printed.

// The states a check is in. Each host's own vocabulary is collapsed into these.
const (
	CheckPassed    = "passed"
	CheckFailed    = "failed"
	CheckRunning   = "running"
	CheckSkipped   = "skipped"
	CheckCancelled = "cancelled"
)

// PrCheck is one check on a pull request.
type PrCheck struct {
	Name  string `json:"name"`
	State string `json:"state"`
	// URL opens the check on the host; "" when the host gave none.
	URL string `json:"url"`
	// Detail is what the host itself says about how it ended — a check run's output title, a
	// build's first errors; "" when it says nothing.
	Detail string `json:"detail"`

	// logRef is how this check's log is fetched, in the host's own terms; "" when it keeps none
	// that can be read. Not on the wire: it means nothing to the renderer.
	logRef string
}

// HasLog reports whether the host keeps a log this check's failure can be read from.
func (c PrCheck) HasLog() bool { return c.logRef != "" }

// maxCheckLogBytes bounds how much of one log is read. What explains a failure is at its end, and
// a build log runs to tens of megabytes.
const maxCheckLogBytes = 16 << 20

// ---- GitHub -------------------------------------------------------------------------------------

type rawCheckRun struct {
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	Conclusion *string `json:"conclusion"`
	HTMLURL    string  `json:"html_url"`
	DetailsURL string  `json:"details_url"`
	Output     struct {
		Title   *string `json:"title"`
		Summary *string `json:"summary"`
	} `json:"output"`
}

type rawCommitStatus struct {
	Context     string  `json:"context"`
	State       string  `json:"state"`
	Description *string `json:"description"`
	TargetURL   *string `json:"target_url"`
}

// actionsJobURL is how a check run that is a GitHub Actions job names it: the documentation does
// not promise a check run's id is its job's, and the job is what the log is asked for by.
var actionsJobURL = regexp.MustCompile(`/actions/runs/\d+/job/(\d+)`)

// Checks are the check runs and the commit statuses on the pull request's head (REVIEW-054).
//
// Both, because a repository's CI is one or the other and sometimes each: GitHub Actions and most
// apps report check runs, older integrations report statuses. One page of a hundred of each — a
// head with more than that is not something a person reads a list of.
func (c GitHubClient) Checks(ctx context.Context, owner, repo string, number int64) ([]PrCheck, error) {
	head, err := c.HeadSHA(ctx, owner, repo, number)
	if err != nil {
		return nil, err
	}

	var runs struct {
		CheckRuns []rawCheckRun `json:"check_runs"`
	}
	runsURL := fmt.Sprintf("%s/commits/%s/check-runs?filter=latest&per_page=%d", c.repoRoot(owner, repo), head, githubMaxPerPage)
	if err := c.get(ctx, runsURL, &runs); err != nil {
		return nil, err
	}

	var combined struct {
		Statuses []rawCommitStatus `json:"statuses"`
	}
	statusURL := fmt.Sprintf("%s/commits/%s/status?per_page=%d", c.repoRoot(owner, repo), head, githubMaxPerPage)
	if err := c.get(ctx, statusURL, &combined); err != nil {
		return nil, err
	}

	checks := make([]PrCheck, 0, len(runs.CheckRuns)+len(combined.Statuses))
	for _, run := range runs.CheckRuns {
		check := PrCheck{Name: run.Name, State: githubCheckState(run.Status, run.Conclusion), URL: run.HTMLURL}
		if run.Output.Title != nil {
			check.Detail = strings.TrimSpace(*run.Output.Title)
		}
		for _, url := range []string{run.DetailsURL, run.HTMLURL} {
			if match := actionsJobURL.FindStringSubmatch(url); match != nil {
				check.logRef = match[1]
				break
			}
		}
		checks = append(checks, check)
	}
	for _, status := range combined.Statuses {
		check := PrCheck{Name: status.Context, State: githubStatusState(status.State)}
		if status.TargetURL != nil {
			check.URL = *status.TargetURL
		}
		if status.Description != nil {
			check.Detail = strings.TrimSpace(*status.Description)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

// githubCheckState collapses a check run's status and conclusion. An unknown conclusion is a
// failure: it is something the run did not pass, and calling it passed would hide it.
func githubCheckState(status string, conclusion *string) string {
	if status != "completed" || conclusion == nil {
		return CheckRunning
	}
	switch *conclusion {
	case "success", "neutral":
		return CheckPassed
	case "skipped":
		return CheckSkipped
	case "cancelled":
		return CheckCancelled
	default: // failure, timed_out, action_required, startup_failure, stale
		return CheckFailed
	}
}

func githubStatusState(state string) string {
	switch state {
	case "success":
		return CheckPassed
	case "pending":
		return CheckRunning
	default: // failure, error
		return CheckFailed
	}
}

// JobLog is the text a GitHub Actions job printed.
//
// The endpoint answers a redirect to a short-lived signed URL on another host; the client follows
// it, and Go drops the `Authorization` header when it does, which is what that URL wants.
func (c GitHubClient) JobLog(ctx context.Context, owner, repo, jobID string) (string, error) {
	url := fmt.Sprintf("%s/actions/jobs/%s/logs", c.repoRoot(owner, repo), jobID)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("build the log request for %s: %w", url, err)
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Accept", githubAccept)
	request.Header.Set("User-Agent", githubUserAgent)
	request.Header.Set("X-GitHub-Api-Version", githubAPIVersion)

	response, err := c.client.Do(request)
	if err != nil {
		return "", &GitHubError{Err: err}
	}
	defer func() { _ = response.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(response.Body, maxCheckLogBytes))
	if err != nil {
		return "", &GitHubError{Err: err}
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", newGitHubStatusError(response.StatusCode, string(raw))
	}
	return string(raw), nil
}

func (h gitHubHost) Checks(ctx context.Context, number int64) ([]PrCheck, error) {
	return h.client.Checks(ctx, h.owner, h.repo, number)
}

func (h gitHubHost) CheckLog(ctx context.Context, check PrCheck) (string, error) {
	if check.logRef == "" {
		return "", nil
	}
	return h.client.JobLog(ctx, h.owner, h.repo, check.logRef)
}

// ---- Azure DevOps -------------------------------------------------------------------------------

type rawAzureBuild struct {
	ID          int64  `json:"id"`
	BuildNumber string `json:"buildNumber"`
	Status      string `json:"status"`
	Result      string `json:"result"`
	Definition  struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"definition"`
	Links struct {
		Web struct {
			Href string `json:"href"`
		} `json:"web"`
	} `json:"_links"`
}

type rawAzureTimeline struct {
	Records []struct {
		Type   string `json:"type"`
		Name   string `json:"name"`
		Result string `json:"result"`
		Order  int    `json:"order"`
		Log    *struct {
			ID int64 `json:"id"`
		} `json:"log"`
		Issues []struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"issues"`
	} `json:"records"`
}

// azureMaxFailedLogs bounds how many failed tasks' logs one build contributes: the first failure
// is the cause and the ones after it are usually its echo.
const azureMaxFailedLogs = 3

// Checks are the builds Azure Pipelines ran for the pull request, the newest of each pipeline
// (REVIEW-054).
//
// A pull request's validation builds run on its merge ref, which is how they are found. A failed
// build's detail is the errors its timeline recorded, and its log reference names the tasks that
// failed — a build has no one log, only its tasks'.
func (c AzureClient) Checks(ctx context.Context, project, repoID string, prID int64) ([]PrCheck, error) {
	url := withVersion(fmt.Sprintf(
		"%s/_apis/build/builds?branchName=refs/pull/%d/merge&repositoryId=%s&repositoryType=TfsGit&queryOrder=queueTimeDescending&$top=50",
		c.projectRoot(project), prID, repoID), azureAPIVersion)
	var found azureList[rawAzureBuild]
	if err := c.get(ctx, url, &found); err != nil {
		return nil, err
	}

	checks := make([]PrCheck, 0, len(found.Value))
	seen := make(map[int64]bool, len(found.Value))
	for _, build := range found.Value {
		// Newest first: a pipeline's earlier runs on this pull request are history.
		if seen[build.Definition.ID] {
			continue
		}
		seen[build.Definition.ID] = true

		check := PrCheck{Name: build.Definition.Name, State: azureBuildState(build.Status, build.Result), URL: build.Links.Web.Href}
		if check.State == CheckFailed {
			// Best effort: a timeline that cannot be read leaves a failed check with no detail
			// and no log, which is still a failed check the list should show.
			check.Detail, check.logRef = c.failedTasks(ctx, project, build.ID)
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func azureBuildState(status, result string) string {
	if status != "completed" {
		return CheckRunning
	}
	switch result {
	case "succeeded", "partiallySucceeded":
		return CheckPassed
	case "canceled":
		return CheckCancelled
	default: // failed, none
		return CheckFailed
	}
}

// failedTasks reads a build's timeline for the errors it recorded and the logs of the tasks that
// failed, as `<build>:<log>,<log>`.
func (c AzureClient) failedTasks(ctx context.Context, project string, buildID int64) (detail, logRef string) {
	url := withVersion(fmt.Sprintf("%s/_apis/build/builds/%d/timeline", c.projectRoot(project), buildID), azureAPIVersion)
	var timeline rawAzureTimeline
	if err := c.get(ctx, url, &timeline); err != nil {
		return "", ""
	}

	messages := make([]string, 0, 4)
	logs := make([]string, 0, azureMaxFailedLogs)
	for _, record := range timeline.Records {
		if record.Result != "failed" {
			continue
		}
		for _, issue := range record.Issues {
			if issue.Type == "error" && len(messages) < cap(messages) {
				messages = append(messages, strings.TrimSpace(issue.Message))
			}
		}
		if record.Type == "Task" && record.Log != nil && len(logs) < azureMaxFailedLogs {
			logs = append(logs, strconv.FormatInt(record.Log.ID, 10))
		}
	}
	if len(logs) > 0 {
		logRef = strconv.FormatInt(buildID, 10) + ":" + strings.Join(logs, ",")
	}
	return strings.Join(messages, " · "), logRef
}

// BuildLogs is the text of a failed build's failed tasks, one after another.
func (c AzureClient) BuildLogs(ctx context.Context, project, logRef string) (string, error) {
	buildID, logIDs, found := strings.Cut(logRef, ":")
	if !found {
		return "", nil
	}
	var text strings.Builder
	for logID := range strings.SplitSeq(logIDs, ",") {
		url := withVersion(fmt.Sprintf("%s/_apis/build/builds/%s/logs/%s", c.projectRoot(project), buildID, logID), azureAPIVersion)
		log, err := c.text(ctx, url)
		if err != nil {
			return "", err
		}
		text.WriteString(log)
		if !strings.HasSuffix(log, "\n") {
			text.WriteString("\n")
		}
	}
	return text.String(), nil
}

// text reads one response as plain text. Without the `Accept`, a log comes back as JSON or a zip.
func (c AzureClient) text(ctx context.Context, url string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("build the request for %s: %w", url, err)
	}
	c.authorize(request)
	request.Header.Set("Accept", "text/plain")

	response, err := c.client.Do(request)
	if err != nil {
		return "", &AzureError{Err: err}
	}
	defer func() { _ = response.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(response.Body, maxCheckLogBytes))
	if err != nil {
		return "", &AzureError{Err: err}
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", newAzureStatusError(response.StatusCode, string(raw))
	}
	return string(raw), nil
}

func (h azureHost) Checks(ctx context.Context, number int64) ([]PrCheck, error) {
	return h.client.Checks(ctx, h.project, h.repoID, number)
}

func (h azureHost) CheckLog(ctx context.Context, check PrCheck) (string, error) {
	if check.logRef == "" {
		return "", nil
	}
	return h.client.BuildLogs(ctx, h.project, check.logRef)
}
