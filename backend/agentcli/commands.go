package agentcli

import (
	"context"

	"github.com/gastonlarap-a11y/code-flow/backend/bridge"
)

// Register adds `agent_cli_status` and `agent_cli_update` (CLI-004). They need no database.
func Register(r *bridge.Registry, service *Service) {
	r.Add("agent_cli_status", func(ctx context.Context, _ bridge.Params) (any, error) {
		return service.Statuses(ctx), nil
	})
	r.Add("agent_cli_update", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "id")
		if err != nil {
			return nil, err
		}
		return service.Update(ctx, id)
	})
}
