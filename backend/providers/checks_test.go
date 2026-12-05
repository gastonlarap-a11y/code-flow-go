package providers_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge/jsonwire"
	"github.com/gastonlarap-a11y/code-flow/backend/providers"
)

// What a pull request's CI says, on either host (REVIEW-054).

const gitHubPullAtTip = `{"number":7,"head":{"ref":"f","sha":"tip123"},"base":{"ref":"main"},"user":{"login":"g"}}`

func TestGitHubChecksAreTheHeadsCheckRunsAndItsStatuses(t *testing.T) {
	host := newFakeGitHub(t)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/pulls/7", http.StatusOK, gitHubPullAtTip)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/commits/tip123/check-runs", http.StatusOK, `{"total_count":5,"check_runs":[
		{"name":"Backend","status":"completed","conclusion":"failure",
		 "html_url":"https://github.test/acme/widget/actions/runs/11/job/222",
		 "details_url":"https://github.test/acme/widget/actions/runs/11/job/222",
		 "output":{"title":"3 tests failed","summary":null}},
		{"name":"Renderer","status":"completed","conclusion":"success","html_url":"https://github.test/r","output":{"title":null}},
		{"name":"Deploy","status":"in_progress","conclusion":null,"html_url":"https://github.test/d","output":{}},
		{"name":"Docs","status":"completed","conclusion":"skipped","html_url":"https://github.test/s","output":{}},
		{"name":"Scan","status":"completed","conclusion":"timed_out","html_url":"https://scanner.test/report/9","output":{}}
	]}`)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/commits/tip123/status", http.StatusOK, `{"state":"failure","statuses":[
		{"context":"ci/legacy","state":"error","description":"Build broke","target_url":"https://ci.test/1"},
		{"context":"ci/lint","state":"pending","description":null,"target_url":null}
	]}`)

	checks, err := providers.NewGitHubHost(host.client(), "acme", "widget").Checks(t.Context(), 7)

	require.NoError(t, err)
	type seen struct {
		name, state, detail string
		hasLog              bool
	}
	got := make([]seen, 0, len(checks))
	for _, check := range checks {
		got = append(got, seen{check.Name, check.State, check.Detail, check.HasLog()})
	}
	assert.Equal(t, []seen{
		{"Backend", providers.CheckFailed, "3 tests failed", true},
		{"Renderer", providers.CheckPassed, "", false},
		{"Deploy", providers.CheckRunning, "", false},
		{"Docs", providers.CheckSkipped, "", false},
		// Not passed is failed, and a check that is not an Actions job has no log to fetch.
		{"Scan", providers.CheckFailed, "", false},
		{"ci/legacy", providers.CheckFailed, "Build broke", false},
		{"ci/lint", providers.CheckRunning, "", false},
	}, got)
	assert.Equal(t, "https://ci.test/1", checks[5].URL)
}

func TestGitHubChecksOfAHeadWithNoneAreAnEmptyList(t *testing.T) {
	host := newFakeGitHub(t)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/pulls/7", http.StatusOK, gitHubPullAtTip)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/commits/tip123/check-runs", http.StatusOK, `{"total_count":0,"check_runs":[]}`)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/commits/tip123/status", http.StatusOK, `{"state":"pending","statuses":[]}`)

	checks, err := providers.NewGitHubHost(host.client(), "acme", "widget").Checks(t.Context(), 7)

	require.NoError(t, err)
	assert.Empty(t, checks)
	require.NoError(t, jsonwire.AssertNoNilSlices(checks))
}

func TestGitHubCheckLogIsTheJobsLogAndNothingForACheckWithoutOne(t *testing.T) {
	host := newFakeGitHub(t)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/pulls/7", http.StatusOK, gitHubPullAtTip)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/commits/tip123/check-runs", http.StatusOK, `{"check_runs":[
		{"name":"Backend","status":"completed","conclusion":"failure","html_url":"https://github.test/acme/widget/actions/runs/11/job/222","output":{}},
		{"name":"Scan","status":"completed","conclusion":"failure","html_url":"https://scanner.test/9","output":{}}
	]}`)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/commits/tip123/status", http.StatusOK, `{"statuses":[]}`)
	host.answer(http.MethodGet, "/api/v3/repos/acme/widget/actions/jobs/222/logs", http.StatusOK, "--- FAIL: TestGreet\nexit status 1\n")
	publisher := providers.NewGitHubHost(host.client(), "acme", "widget")
	checks, err := publisher.Checks(t.Context(), 7)
	require.NoError(t, err)
	asked := len(host.requests)

	log, err := publisher.CheckLog(t.Context(), checks[0])
	require.NoError(t, err)
	assert.Equal(t, "--- FAIL: TestGreet\nexit status 1\n", log)

	none, err := publisher.CheckLog(t.Context(), checks[1])
	require.NoError(t, err)
	assert.Empty(t, none)
	assert.Len(t, host.requests, asked+1, "a check with no log asks the host nothing")
}

func TestAzureChecksAreTheNewestBuildOfEachPipelineOnTheMergeRef(t *testing.T) {
	host := newFakeAzure(t)
	host.answer(http.MethodGet, "/contoso/Dev/_apis/build/builds", http.StatusOK, `{"value":[
		{"id":31,"buildNumber":"31","status":"completed","result":"failed","definition":{"id":4,"name":"CI"},"_links":{"web":{"href":"https://ado.test/31"}}},
		{"id":30,"buildNumber":"30","status":"completed","result":"succeeded","definition":{"id":4,"name":"CI"},"_links":{"web":{"href":"https://ado.test/30"}}},
		{"id":29,"buildNumber":"29","status":"inProgress","result":"","definition":{"id":5,"name":"Docs"},"_links":{"web":{"href":"https://ado.test/29"}}},
		{"id":28,"buildNumber":"28","status":"completed","result":"canceled","definition":{"id":6,"name":"Deploy"},"_links":{"web":{"href":"https://ado.test/28"}}}
	]}`)
	host.answer(http.MethodGet, "/contoso/Dev/_apis/build/builds/31/timeline", http.StatusOK, `{"records":[
		{"type":"Stage","name":"Build","result":"failed","issues":[]},
		{"type":"Task","name":"go test","result":"failed","log":{"id":12},"issues":[
			{"type":"error","message":"Bash exited with code '1'."},{"type":"warning","message":"deprecated"}]},
		{"type":"Task","name":"checkout","result":"succeeded","log":{"id":3},"issues":[]}
	]}`)
	host.answer(http.MethodGet, "/contoso/Dev/_apis/build/builds/31/logs/12", http.StatusOK, "--- FAIL: TestGreet")
	publisher := providers.NewAzureHost(host.client("contoso"), "Dev", "r")

	checks, err := publisher.Checks(t.Context(), 7)

	require.NoError(t, err)
	require.Len(t, checks, 3, "an earlier run of the same pipeline is history")
	assert.Equal(t, providers.PrCheck{Name: "CI", State: providers.CheckFailed, URL: "https://ado.test/31", Detail: "Bash exited with code '1'."},
		providers.PrCheck{Name: checks[0].Name, State: checks[0].State, URL: checks[0].URL, Detail: checks[0].Detail})
	assert.Equal(t, providers.CheckRunning, checks[1].State)
	assert.Equal(t, providers.CheckCancelled, checks[2].State)
	assert.Contains(t, host.seen()[0].Query, "branchName=refs/pull/7/merge")

	log, err := publisher.CheckLog(t.Context(), checks[0])
	require.NoError(t, err)
	assert.Equal(t, "--- FAIL: TestGreet\n", log)
	last := host.seen()[len(host.seen())-1]
	assert.Equal(t, "text/plain", last.Header.Get("Accept"), "without it Azure answers JSON or a zip")
}

// A failed build whose timeline cannot be read is still a failed check: listed, with no detail.
func TestAzureFailedBuildWithNoReadableTimelineIsStillListed(t *testing.T) {
	host := newFakeAzure(t)
	host.answer(http.MethodGet, "/contoso/Dev/_apis/build/builds", http.StatusOK, `{"value":[
		{"id":31,"status":"completed","result":"failed","definition":{"id":4,"name":"CI"},"_links":{"web":{"href":"https://ado.test/31"}}}
	]}`)
	publisher := providers.NewAzureHost(host.client("contoso"), "Dev", "r")

	checks, err := publisher.Checks(t.Context(), 7)

	require.NoError(t, err)
	require.Len(t, checks, 1)
	assert.Equal(t, providers.CheckFailed, checks[0].State)
	assert.False(t, checks[0].HasLog())
}

func TestACheckOnTheWireIsFourFields(t *testing.T) {
	raw, err := jsonwire.Marshal(providers.PrCheck{Name: "CI", State: providers.CheckFailed, URL: "u", Detail: "d"})

	require.NoError(t, err)
	assert.JSONEq(t, `{"name":"CI","state":"failed","url":"u","detail":"d"}`, string(raw))
}
