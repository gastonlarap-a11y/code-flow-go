package dbbrowse

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/gastonlarap-a11y/coraflow/backend/dbml"
)

// DBB-006: the one shape of SELECT whose result can be edited, and the shapes that cannot.
func TestParseSourceRecognisesOnlyAReadOfOneTable(t *testing.T) {
	type want struct {
		schema string // "" when none was written
		table  string
	}
	accepted := map[string]struct {
		driver, text string
		want         want
	}{
		"star":                     {dbml.DriverPostgres, "SELECT * FROM customers", want{"", "customers"}},
		"schema and lower select":  {dbml.DriverPostgres, "select * from public.customers where id > 3", want{"public", "customers"}},
		"columns":                  {dbml.DriverPostgres, "SELECT id, name FROM customers ORDER BY name, id LIMIT 10 OFFSET 5", want{"", "customers"}},
		"alias and qualified":      {dbml.DriverPostgres, "SELECT c.id, c.name FROM customers AS c WHERE c.id = 1", want{"", "customers"}},
		"alias without AS":         {dbml.DriverPostgres, "SELECT c.* FROM customers c", want{"", "customers"}},
		"qualified by the table":   {dbml.DriverPostgres, "SELECT customers.id FROM public.customers", want{"public", "customers"}},
		"quoted names":             {dbml.DriverIRIS, `SELECT * FROM "Siniestro_Remote"."CatComuna" WHERE "Nombre" LIKE 'a%'`, want{"Siniestro_Remote", "CatComuna"}},
		"IRIS TOP":                 {dbml.DriverIRIS, "SELECT TOP 100 * FROM SQLUser.customers", want{"SQLUser", "customers"}},
		"SQL Server TOP (n)":       {dbml.DriverSQLServer, "SELECT TOP (10) [id] FROM [dbo].[customers]", want{"dbo", "customers"}},
		"subquery in WHERE":        {dbml.DriverPostgres, "SELECT * FROM orders WHERE customer_id IN (SELECT id FROM customers JOIN x ON 1=1)", want{"", "orders"}},
		"MySQL LIMIT a, b":         {dbml.DriverMySQL, "SELECT * FROM `shop`.`orders` LIMIT 5, 10", want{"shop", "orders"}},
		"comments":                 {dbml.DriverPostgres, "/* a */ SELECT * -- b\n FROM customers", want{"", "customers"}},
		"FETCH":                    {dbml.DriverSQLServer, "SELECT * FROM t ORDER BY id OFFSET 0 ROWS FETCH NEXT 5 ROWS ONLY", want{"", "t"}},
		"a keyword-like string":    {dbml.DriverPostgres, "SELECT * FROM t WHERE note = 'x JOIN y, z'", want{"", "t"}},
		"IRIS percent column name": {dbml.DriverIRIS, "SELECT %ID, name FROM t", want{"", "t"}},
	}
	for name, c := range accepted {
		t.Run(name, func(t *testing.T) {
			query, ok := parseSource(c.text, c.driver)
			if !assert.True(t, ok) {
				return
			}
			assert.Equal(t, c.want.table, query.table.text)
			if c.want.schema == "" {
				assert.Nil(t, query.schema)
			} else if assert.NotNil(t, query.schema) {
				assert.Equal(t, c.want.schema, query.schema.text)
			}
		})
	}

	refused := map[string]struct{ driver, text string }{
		"join":                    {dbml.DriverPostgres, "SELECT * FROM orders JOIN customers ON customers.id = orders.customer_id"},
		"left join after alias":   {dbml.DriverPostgres, "SELECT o.* FROM orders o LEFT JOIN customers c ON c.id = o.customer_id"},
		"comma join":              {dbml.DriverPostgres, "SELECT * FROM orders, customers"},
		"subquery in FROM":        {dbml.DriverPostgres, "SELECT * FROM (SELECT * FROM t) x"},
		"column alias":            {dbml.DriverPostgres, "SELECT name AS id FROM customers"},
		"bare column alias":       {dbml.DriverPostgres, "SELECT name id FROM customers"},
		"expression":              {dbml.DriverPostgres, "SELECT id + 1 FROM customers"},
		"function":                {dbml.DriverPostgres, "SELECT count(*) FROM customers"},
		"literal":                 {dbml.DriverPostgres, "SELECT 1 FROM customers"},
		"distinct":                {dbml.DriverPostgres, "SELECT DISTINCT name FROM customers"},
		"group by":                {dbml.DriverPostgres, "SELECT name FROM customers GROUP BY name"},
		"union":                   {dbml.DriverPostgres, "SELECT id FROM a UNION SELECT id FROM b"},
		"another table qualifier": {dbml.DriverPostgres, "SELECT other.id FROM customers"},
		"qualifier is not alias":  {dbml.DriverPostgres, "SELECT customers.id FROM customers c"},
		"no FROM":                 {dbml.DriverPostgres, "SELECT 1"},
		"not a select":            {dbml.DriverPostgres, "UPDATE t SET a = 1"},
		"CTE":                     {dbml.DriverPostgres, "WITH x AS (SELECT 1) SELECT * FROM x"},
		"three-part table":        {dbml.DriverSQLServer, "SELECT * FROM db.dbo.t"},
		"table hint":              {dbml.DriverSQLServer, "SELECT * FROM t WITH (NOLOCK)"},
		"function in FROM":        {dbml.DriverPostgres, "SELECT * FROM generate_series(1, 3)"},
		"select into":             {dbml.DriverSQLServer, "SELECT * INTO copy FROM t"},
		"for update":              {dbml.DriverPostgres, "SELECT * FROM t FOR UPDATE"},
		"MySQL double quotes":     {dbml.DriverMySQL, `SELECT * FROM "t"`},
	}
	for name, c := range refused {
		t.Run(name, func(t *testing.T) {
			_, ok := parseSource(c.text, c.driver)
			assert.False(t, ok)
		})
	}
}

func TestResolveSourceFindsTheTableTheQueryNames(t *testing.T) {
	snapshot := dbml.SchemaSnapshot{Tables: []dbml.SnapshotTable{
		{Schema: "public", Name: "customers"},
		{Schema: "sales", Name: "customers"},
		{Schema: "sales", Name: "Orders"},
		{Schema: "sales", Name: "orders"},
		{Schema: "audit", Name: "log"},
	}}
	resolve := func(text string) string {
		query, ok := parseSource(text, dbml.DriverPostgres)
		if !ok {
			return "unparsed"
		}
		table, ok := resolveSource(snapshot, dbml.DriverPostgres, query)
		if !ok {
			return "none"
		}
		return table.Schema + "." + table.Name
	}

	assert.Equal(t, "sales.customers", resolve("SELECT * FROM sales.customers"))
	assert.Equal(t, "public.customers", resolve("SELECT * FROM customers"), "two schemas: the default one")
	assert.Equal(t, "audit.log", resolve("SELECT * FROM LOG"), "one table of that name, in any case")
	assert.Equal(t, "sales.orders", resolve("SELECT * FROM sales.orders"), "a bare name picks the one written exactly")
	assert.Equal(t, "sales.Orders", resolve(`SELECT * FROM sales."Orders"`))
	assert.Equal(t, "none", resolve(`SELECT * FROM sales."ORDERS"`), "quoted compares exactly")
	assert.Equal(t, "none", resolve("SELECT * FROM missing"))
}
