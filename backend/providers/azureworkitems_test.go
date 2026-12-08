package providers_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gastonlarap-a11y/code-flow/backend/providers"
)

// What is left of the port of AzureWorkItemClientTests: the one read a review's user story makes.
// Same harness as the pull-request client's, because the two share a transport on purpose: a
// refused PAT must be reported identically by both.

// `PROV-047`: a work item's fields cannot be a record. Azure keys every field by reference name, a
// customised process adds its own, and a fixed shape would drop every one of them — which is where
// a team's acceptance criteria live.
func TestAWorkItemKeepsEveryCustomField(t *testing.T) {
	host := newFakeAzure(t)
	host.answer(http.MethodGet, "/contoso/Payments/_apis/wit/workitems/1234", http.StatusOK, `{
		"id": 1234,
		"rev": 7,
		"fields": {
			"System.Title": "Exportar la factura",
			"System.State": "Active",
			"System.CommentCount": 4,
			"System.AssignedTo": {"displayName": "Ada Lovelace", "uniqueName": "ada@contoso.test"},
			"Custom.8f3a1c2e": "<div>criterios del equipo</div>"
		}
	}`)

	item, err := host.client("contoso").GetWorkItem(t.Context(), "Payments", 1234)
	require.NoError(t, err)

	assert.Equal(t, int64(1234), item.ID)
	assert.Equal(t, int64(7), item.Rev)
	assert.Equal(t, "Exportar la factura", item.Text("System.Title"))
	assert.Equal(t, "<div>criterios del equipo</div>", item.Text("Custom.8f3a1c2e"),
		"a GUID-named custom field survives")

	t.Run("reading a non-string field as text answers nothing rather than failing", func(t *testing.T) {
		// `System.CommentCount` is a number. Losing the whole work item over it would be the wrong
		// trade, since nothing here needs that field.
		assert.Empty(t, item.Text("System.CommentCount"))
		assert.Empty(t, item.Text("System.NoSuchField"))
	})

	t.Run("the expand is asked for", func(t *testing.T) {
		assert.Contains(t, host.last().Query, "$expand=all")
	})
}

// A refused PAT is reported here exactly as it is on the pull-request side — the two share the
// transport so they cannot drift.
func TestARefusedPATIsClassifiedOnTheBoardsClientToo(t *testing.T) {
	host := newFakeAzure(t)
	host.answer(http.MethodGet, "/contoso/Payments/_apis/wit/workitems/1234",
		http.StatusUnauthorized, "<!DOCTYPE html><html><body>sign in</body></html>")

	_, err := host.client("contoso").GetWorkItem(t.Context(), "Payments", 1234)
	require.Error(t, err)

	var azure *providers.AzureError
	require.ErrorAs(t, err, &azure)
	assert.True(t, azure.Unauthorized)
	assert.Contains(t, azure.Body, "sign-in page",
		"tens of kilobytes of markup do not go where an error toast goes")
}
