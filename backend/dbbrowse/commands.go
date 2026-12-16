package dbbrowse

import (
	"context"

	"github.com/gastonlarap-a11y/coraflow/backend/bridge"
	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// Deps is what the table browser needs from the composition root.
type Deps struct {
	// Connections finds a saved connection and its password: the schema designer's own store and
	// credentials (`dbml.Deps`), so both features read one list.
	Connections Resolver
}

// Register adds the browser's six commands (26-db-browser.md).
//
// A failure to reach the database carries the same `DB_CONNECTION_REFUSED: ` sentinel the schema
// designer's commands do, put on here at the boundary (XLANG-018).
func Register(r *bridge.Registry, deps Deps) {
	browser := NewBrowser(deps.Connections)

	r.Add("db_read_schema", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "connectionId")
		if err != nil {
			return nil, err
		}
		refresh, err := bridge.ArgOr(p, "refresh", false)
		if err != nil {
			return nil, err
		}
		snapshot, err := browser.ReadSchema(ctx, id, refresh)
		if err != nil {
			return nil, dbml.CommandError(err)
		}
		return snapshot, nil
	})

	r.Add("db_list_schemas", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "connectionId")
		if err != nil {
			return nil, err
		}
		schemas, err := browser.ListSchemas(ctx, id)
		if err != nil {
			return nil, dbml.CommandError(err)
		}
		return schemas, nil
	})

	r.Add("db_browse_rows", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "connectionId")
		if err != nil {
			return nil, err
		}
		request, err := bridge.Arg[BrowseRequest](p, "request")
		if err != nil {
			return nil, err
		}
		refresh, err := bridge.ArgOr(p, "refreshSchema", false)
		if err != nil {
			return nil, err
		}
		page, err := browser.Browse(ctx, id, request, refresh)
		if err != nil {
			return nil, dbml.CommandError(err)
		}
		return page, nil
	})

	r.Add("db_count_rows", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "connectionId")
		if err != nil {
			return nil, err
		}
		request, err := bridge.Arg[BrowseRequest](p, "request")
		if err != nil {
			return nil, err
		}
		count, err := browser.Count(ctx, id, request)
		if err != nil {
			return nil, dbml.CommandError(err)
		}
		return count, nil
	})

	r.Add("db_apply_changes", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "connectionId")
		if err != nil {
			return nil, err
		}
		table, err := bridge.Arg[TableRef](p, "table")
		if err != nil {
			return nil, err
		}
		changes, err := bridge.Arg[Changes](p, "changes")
		if err != nil {
			return nil, err
		}
		dryRun, err := bridge.ArgOr(p, "dryRun", false)
		if err != nil {
			return nil, err
		}
		result, err := browser.Apply(ctx, id, table, changes, dryRun)
		if err != nil {
			return nil, dbml.CommandError(err)
		}
		return result, nil
	})

	r.Add("db_run_sql", func(ctx context.Context, p bridge.Params) (any, error) {
		id, err := bridge.Arg[string](p, "connectionId")
		if err != nil {
			return nil, err
		}
		script, err := bridge.Arg[string](p, "sql")
		if err != nil {
			return nil, err
		}
		confirmed, err := bridge.ArgOr(p, "confirmed", false)
		if err != nil {
			return nil, err
		}
		result, err := browser.Run(ctx, id, script, confirmed)
		if err != nil {
			return nil, dbml.CommandError(err)
		}
		return result, nil
	})
}
