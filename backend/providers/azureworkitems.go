package providers

import (
	"context"
	"encoding/json"
	"fmt"
)

// The Azure Boards client (PROV-047), reduced to the one read a review needs: a work item the
// person attached as the user story (24-user-story.md STORY-001).
//
// A sibling of the pull-request endpoints rather than part of them: pull requests and work items are
// separate features that share a host. They share this file's transport with `AzureClient`, so a
// refused PAT is reported here exactly as `DIVERGENCE-PROV-b` specifies and the organisation cannot
// be normalised one way for one feature and another way for the other.

// RawWorkItem is one work item as Azure returns it.
//
// `Fields` is a map and cannot be a struct (PROV-047): Azure keys every field by reference name —
// `System.Title`, `Microsoft.VSTS.Common.AcceptanceCriteria` — a customised process adds its own,
// and one real board carries sixteen `Custom.*` fields, four of them named by GUID. A fixed shape
// would drop every one of them.
//
// The values stay `json.RawMessage` because they are not all strings: `System.AssignedTo` is an
// identity object and `System.CommentCount` a number. Reading one as the wrong type is then a
// caller's decision at the one place it matters, rather than a decode failure that loses the whole
// work item.
type RawWorkItem struct {
	ID     int64                      `json:"id"`
	Rev    int64                      `json:"rev"`
	Fields map[string]json.RawMessage `json:"fields"`
}

// Text reads one field as a string, answering "" for an absent field and for one that is not text.
//
// The two are not told apart on purpose: every caller here wants "the title, or nothing", and a
// board whose process made `System.Title` an object would otherwise fail a review rather than read
// a work item with a blank title.
func (w RawWorkItem) Text(field string) string {
	raw, found := w.Fields[field]
	if !found {
		return ""
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return ""
	}
	return value
}

// GetWorkItem reads one work item with every field and relation it carries.
func (c AzureClient) GetWorkItem(ctx context.Context, project string, id int64) (RawWorkItem, error) {
	var item RawWorkItem
	url := withVersion(
		fmt.Sprintf("%s/_apis/wit/workitems/%d?$expand=all", c.projectRoot(project), id),
		azureAPIVersion)
	if err := c.get(ctx, url, &item); err != nil {
		return RawWorkItem{}, err
	}
	return item, nil
}
