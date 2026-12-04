package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// adoConnectionsKey is the setting the renderer keeps its Azure DevOps connections in
// (`frontend/src/lib/adoConnections.ts`): a JSON array of `{ "org": "…" }`.
const adoConnectionsKey = "ado_connections"

type settingReader interface {
	GetSetting(ctx context.Context, key string) (*string, error)
}

// savedADOOrgs reads the organisations the user connected in Settings, spelled as typed.
func savedADOOrgs(ctx context.Context, settings settingReader) ([]string, error) {
	raw, err := settings.GetSetting(ctx, adoConnectionsKey)
	if err != nil || raw == nil || *raw == "" {
		return nil, err
	}
	var connections []struct {
		Org string `json:"org"`
	}
	if err := json.Unmarshal([]byte(*raw), &connections); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", adoConnectionsKey, err)
	}
	orgs := make([]string, 0, len(connections))
	for _, c := range connections {
		orgs = append(orgs, c.Org)
	}
	return orgs, nil
}

// sameOrgOtherCase returns the saved organisation equal to `org` ignoring case but spelled
// differently — the exact spelling was already tried by the caller.
func sameOrgOtherCase(org string, saved []string) (string, bool) {
	for _, candidate := range saved {
		if candidate != org && strings.EqualFold(candidate, org) {
			return candidate, true
		}
	}
	return "", false
}
