package dbml

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestForeignTableParameterReadsTheRemoteTable(t *testing.T) {
	cases := map[string]struct {
		parameters string
		want       string
		found      bool
	}{
		"as IRIS writes it": {
			`COLUMNS="", QUERY="", TABLE="siniestro.Siniestro", VALUES="IdSiniestro,Cun"`, "siniestro.Siniestro", true,
		},
		"first":            {`TABLE="dbo.T", VALUES="a"`, "dbo.T", true},
		"a doubled quote":  {`QUERY="", TABLE="""odd"".T"`, `"odd".T`, true},
		"defined by query": {`COLUMNS="", QUERY="SELECT 1", TABLE="", VALUES="x"`, "", false},
		"no table at all":  {`QUERY="SELECT 1"`, "", false},
		"not VALUES' text": {`VALUES="TABLE=""x.y"""`, "", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got, found := foreignTableParameter(c.parameters)
			assert.Equal(t, c.found, found)
			assert.Equal(t, c.want, got)
		})
	}
}

func TestSplitRemoteTableTakesTheLastTwoParts(t *testing.T) {
	cases := map[string]struct{ spelled, schema, table string }{
		"schema.table":         {"siniestro.Siniestro", "siniestro", "Siniestro"},
		"database.schema.name": {"db.dbo.Orders", "dbo", "Orders"},
		"brackets":             {"[dbo].[Order Lines]", "dbo", "Order Lines"},
		"double quotes":        {`"public"."orders"`, "public", "orders"},
		"backticks":            {"`shop`.`orders`", "shop", "orders"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			schema, table, found := splitRemoteTable(c.spelled)
			require.True(t, found)
			assert.Equal(t, c.schema, schema)
			assert.Equal(t, c.table, table)
		})
	}

	_, _, found := splitRemoteTable("Orders")
	assert.False(t, found, "without a schema the server's own default would decide, unknown here")
}

// The case measured: Siniestro_Remote projects SQL Server's siniestro schema, and IRIS declares
// nothing for it.
func TestPlaceRemoteKeysPutsTheServersKeysOnTheIRISTables(t *testing.T) {
	projected := []foreignTable{
		{schema: "Siniestro_Remote", table: "Siniestro", remoteSchema: "siniestro", remoteTable: "Siniestro"},
		{schema: "Siniestro_Remote", table: "CatTipoLey", remoteSchema: "siniestro", remoteTable: "CatTipoLey"},
	}
	columns := map[string][]string{
		"Siniestro_Remote.Siniestro":  {"IdSiniestro", "TipoLey", "TipoPaciente", "Cun"},
		"Siniestro_Remote.CatTipoLey": {"Id", "Label"},
	}
	keys := []constraintRow{
		{schema: "siniestro", table: "Siniestro", constraint: "Siniestro_pkey", column: "IdSiniestro", kind: "p", position: 1},
		{schema: "siniestro", table: "CatTipoLey", constraint: "CatTipoLey_pkey", column: "id", kind: "p", position: 1},
		// A two-column unique key with a member IRIS does not show: dropped whole.
		{schema: "siniestro", table: "Siniestro", constraint: "u_cun", column: "Cun", kind: "u", position: 1},
		{schema: "siniestro", table: "Siniestro", constraint: "u_cun", column: "Hidden", kind: "u", position: 2},
		// A table that is not projected.
		{schema: "siniestro", table: "Other", constraint: "Other_pkey", column: "Id", kind: "p", position: 1},
	}
	refs := []refRow{
		{constraint: "Siniestro_TipoLey_fkey", fromSchema: "siniestro", fromTable: "Siniestro", fromColumn: "TipoLey",
			toSchema: "siniestro", toTable: "CatTipoLey", toColumn: "Id", position: 1},
		// Its target is not projected: it would point at nothing.
		{constraint: "Siniestro_TipoPaciente_fkey", fromSchema: "siniestro", fromTable: "Siniestro", fromColumn: "TipoPaciente",
			toSchema: "siniestro", toTable: "CatTipoPaciente", toColumn: "Id", position: 1},
	}

	placedKeys, placedRefs := placeRemoteKeys(projected, columns, keys, refs)

	assert.Equal(t, []constraintRow{
		{schema: "Siniestro_Remote", table: "Siniestro", constraint: "Siniestro_pkey", column: "IdSiniestro", kind: "p", position: 1},
		{schema: "Siniestro_Remote", table: "CatTipoLey", constraint: "CatTipoLey_pkey", column: "Id", kind: "p", position: 1},
	}, placedKeys, "a column matched without regard to case takes the IRIS spelling")
	assert.Equal(t, []refRow{
		{constraint: "Siniestro_TipoLey_fkey",
			fromSchema: "Siniestro_Remote", fromTable: "Siniestro", fromColumn: "TipoLey",
			toSchema: "Siniestro_Remote", toTable: "CatTipoLey", toColumn: "Id", position: 1},
	}, placedRefs)
}

// Through the builder, the placed rows become what every other table has: a key and a reference.
func TestAForeignTableReadsAsATableWithKeys(t *testing.T) {
	builder := &snapshotBuilder{
		columns: []columnRow{
			{schema: "R", table: "Child", name: "Id", dataType: "integer", position: 1},
			{schema: "R", table: "Child", name: "ParentId", dataType: "integer", position: 2},
			{schema: "R", table: "Parent", name: "Id", dataType: "integer", position: 1},
			{schema: "SQLUser", table: "Local", name: "Id", dataType: "integer", position: 1},
		},
		foreign: map[string]ForeignSource{
			"R.Child":  {Server: "SQLUSER.MSSQL", Table: "dbo.Child"},
			"R.Parent": {Server: "SQLUSER.MSSQL", Table: "dbo.Parent"},
		},
	}
	projected := []foreignTable{
		{schema: "R", table: "Child", remoteSchema: "dbo", remoteTable: "Child"},
		{schema: "R", table: "Parent", remoteSchema: "dbo", remoteTable: "Parent"},
	}
	keys, refs := placeRemoteKeys(projected, columnsByTable(builder.columns),
		[]constraintRow{{schema: "dbo", table: "Child", constraint: "pk", column: "Id", kind: "p", position: 1}},
		[]refRow{{constraint: "fk", fromSchema: "dbo", fromTable: "Child", fromColumn: "ParentId",
			toSchema: "dbo", toTable: "Parent", toColumn: "Id", position: 1}})
	builder.constraints, builder.refs = keys, refs

	snapshot := builder.build()

	require.Len(t, snapshot.Tables, 3)
	child := snapshot.Tables[0]
	assert.Equal(t, "Child", child.Name)
	assert.True(t, child.Columns[0].PK)
	require.NotNil(t, child.Foreign)
	assert.Equal(t, ForeignSource{Server: "SQLUSER.MSSQL", Table: "dbo.Child"}, *child.Foreign)
	assert.Nil(t, snapshot.Tables[2].Foreign, "a table of IRIS's own is not foreign")
	require.Len(t, snapshot.Refs, 1)
	assert.Equal(t, SnapshotRef{
		FromSchema: "R", FromTable: "Child", FromColumns: []string{"ParentId"},
		ToSchema: "R", ToTable: "Parent", ToColumns: []string{"Id"},
	}, snapshot.Refs[0])
}

func TestRemoteKeyStatementsQuoteWhatTheyCannotBind(t *testing.T) {
	keys, refs := remoteKeyStatements("SQLUSER.MSSQL_SINIESTROSERVER", []string{"siniestro", "o'brien"})

	for _, statement := range []string{keys, refs} {
		assert.Contains(t, statement, `THROUGH SERVER "SQLUSER"."MSSQL_SINIESTROSERVER" SELECT `)
		assert.Contains(t, statement, `IN ('siniestro', 'o''brien')`, "THROUGH takes no parameter")
		assert.Contains(t, statement, `CAST(`, "a name in NVARCHAR arrives empty through the driver")
	}

	// CORAFLOW_PRINT_THROUGH=1 prints both, to run them by hand against a real IRIS.
	if os.Getenv("CORAFLOW_PRINT_THROUGH") != "" {
		keys, refs = remoteKeyStatements("SQLUSER.MSSQL_SINIESTROSERVER", []string{"siniestro"})
		t.Logf("\n%s\n%s", keys, refs)
	}
}
