package changereview

import (
	"context"

	"github.com/gastonlarap-a11y/code-flow/backend/ai"
	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
)

// Register adds `review_changes`.
func Register(r *bridge.Registry, deps Deps) {
	// Every parameter is read before anything is resolved: a missing one is a disagreement between
	// the two sides, and reporting it as anything else would send the reader looking in the wrong
	// place.
	r.Add("review_changes", func(ctx context.Context, p bridge.Params) (any, error) {
		request, err := reviewRequest(p)
		if err != nil {
			return nil, err
		}
		text, err := deps.ReviewChanges(ctx, request)
		if err != nil {
			return nil, reviewSentinels(err)
		}
		return text, nil
	})
}

func reviewRequest(p bridge.Params) (ReviewRequest, error) {
	projectID, err := bridge.Arg[string](p, "projectId")
	if err != nil {
		return ReviewRequest{}, err
	}
	jobID, err := bridge.Arg[string](p, "jobId")
	if err != nil {
		return ReviewRequest{}, err
	}
	branch, err := bridge.Arg[string](p, "branch")
	if err != nil {
		return ReviewRequest{}, err
	}
	scope, err := bridge.Arg[string](p, "scope")
	if err != nil {
		return ReviewRequest{}, err
	}
	baseRef, err := bridge.OptionalArg[string](p, "baseRef")
	if err != nil {
		return ReviewRequest{}, err
	}
	storyURL, err := bridge.OptionalArg[string](p, "storyUrl")
	if err != nil {
		return ReviewRequest{}, err
	}
	agent, err := agentOverride(p)
	if err != nil {
		return ReviewRequest{}, err
	}

	return ReviewRequest{
		ProjectID: projectID,
		JobID:     jobID,
		Branch:    branch,
		Scope:     scope,
		BaseRef:   optionalText(baseRef),
		StoryURL:  optionalText(storyURL),
		Agent:     agent,
	}, nil
}

// agentOverride reads the three optional parameters that route a run through an agent's own
// provider and model instead of the per-task cascade.
func agentOverride(p bridge.Params) (*ai.AgentOverride, error) {
	provider, err := bridge.OptionalArg[string](p, "agentProvider")
	if err != nil {
		return nil, err
	}
	model, err := bridge.OptionalArg[string](p, "agentModel")
	if err != nil {
		return nil, err
	}
	prompt, err := bridge.OptionalArg[string](p, "agentPrompt")
	if err != nil {
		return nil, err
	}
	if provider == nil && model == nil && prompt == nil {
		return nil, nil //nolint:nilnil // no override is the ordinary case, not a failure
	}
	return &ai.AgentOverride{
		Provider: optionalText(provider), Model: optionalText(model), Prompt: optionalText(prompt),
	}, nil
}

func optionalText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
