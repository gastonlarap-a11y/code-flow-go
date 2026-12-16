package dbml

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// DBML-030: the connection string, the values the catalogue reports and the IDKEY echo, without a
// server. `iris_integration_test.go` runs the same reader against one.

func TestIRISConnectionString(t *testing.T) {
	host, namespace, user := "db.example", "HSCUSTOM", "_SYSTEM"
	port := int64(51773)
	connection := Connection{Driver: DriverIRIS, Host: &host, Port: &port, Database: &namespace, Username: &user}

	t.Run("names the namespace DATABASE and quotes only the driver's path", func(t *testing.T) {
		values, err := irisFields(connection, "Abc}d{1 =x")
		require.NoError(t, err)
		assert.Equal(t,
			"DRIVER={/kit/libirisodbcur6435.so};HOST=db.example;PORT=51773;DATABASE=HSCUSTOM;UID=_SYSTEM;PWD=Abc}d{1 =x",
			irisConnectionString("/kit/libirisodbcur6435.so", values))
	})

	t.Run("fills in localhost, 1972 and USER", func(t *testing.T) {
		values, err := irisFields(Connection{Driver: DriverIRIS, Username: &user}, "pw")
		require.NoError(t, err)
		assert.Equal(t, irisValues{host: "localhost", port: "1972", namespace: "USER", user: "_SYSTEM", password: "pw"}, values)
	})

	t.Run("refuses a semicolon, naming the field and not the value", func(t *testing.T) {
		_, err := irisFields(connection, "se;cret")
		require.ErrorContains(t, err, "password")
		assert.NotContains(t, err.Error(), "se;cret")

		bad := "US;ER"
		withBadNamespace := connection
		withBadNamespace.Database = &bad
		_, err = irisFields(withBadNamespace, "pw")
		require.ErrorContains(t, err, "namespace")
	})
}

type fakeODBC struct{ opened int }

func (f *fakeODBC) Open(context.Context, func(string) string) (*sql.DB, error) {
	f.opened++
	return nil, sql.ErrConnDone
}

func TestIRISDialRefusals(t *testing.T) {
	t.Run("TLS is refused before the kit is touched", func(t *testing.T) {
		odbc := &fakeODBC{}
		_, err := irisIntrospector{odbc: odbc}.dial(t.Context(), Connection{Driver: DriverIRIS, UseTLS: true}, "")
		require.ErrorIs(t, err, ErrTLSUnsupported)
		assert.Zero(t, odbc.opened)
	})

	t.Run("a caller without the kit cannot open IRIS", func(t *testing.T) {
		require.ErrorIs(t, TestConnection(t.Context(), Connection{Driver: DriverIRIS}, ""), ErrNoODBC)
	})

	t.Run("the kit is reached through Deps", func(t *testing.T) {
		odbc := &fakeODBC{}
		err := Deps{ODBC: odbc}.TestConnection(t.Context(), Connection{Driver: DriverIRIS}, "")
		require.ErrorIs(t, err, sql.ErrConnDone)
		assert.Equal(t, 1, odbc.opened)
	})

	t.Run("IRIS is a known driver", func(t *testing.T) {
		assert.True(t, KnownDriver(DriverIRIS))
	})
}

func TestIRISCatalogueValues(t *testing.T) {
	t.Run("types carry their arguments", func(t *testing.T) {
		valid := func(n int64) sql.NullInt64 { return sql.NullInt64{Int64: n, Valid: true} }
		none := sql.NullInt64{}
		assert.Equal(t, "varchar(120)", irisType("varchar", valid(120), none, none))
		assert.Equal(t, "varbinary(100)", irisType("varbinary", valid(100), none, none))
		assert.Equal(t, "numeric(10,2)", irisType("numeric", none, valid(10), valid(2)))
		assert.Equal(t, "bigint", irisType("bigint", none, valid(19), valid(0)))
		assert.Equal(t, "date", irisType("date", none, none, none))
	})

	t.Run("defaults are read the way the class compiler wrote them", func(t *testing.T) {
		text := func(raw string) string { return *stripIRISDefault(&raw) }
		assert.Equal(t, "hola", text(`"hola"`))
		assert.Equal(t, `say "hi"`, text(`"say ""hi"""`))
		assert.Equal(t, "CURRENT_TIMESTAMP", text("##class(%Library.PosixTime).CurrentTimeStamp(0)"))
		assert.Equal(t, "1", text("1"))
		assert.Nil(t, stripIRISDefault(nil))
	})

	t.Run("a unique key over exactly the primary key is dropped", func(t *testing.T) {
		rows := []constraintRow{
			{schema: "shop", table: "customers", constraint: "IDKEYField_As_PKey", column: "id", kind: "p", position: 1},
			{schema: "shop", table: "customers", constraint: "IDKEY", column: "id", kind: "u", position: 1},
			{schema: "shop", table: "customers", constraint: "EMAIL_UNIQUE", column: "email", kind: "u", position: 1},
			// A table with an IDKEY and no primary key keeps it: it is that table's only key.
			{schema: "shop", table: "legacy", constraint: "IDKEY", column: "code", kind: "u", position: 1},
		}
		kept := withoutIDKeyEchoes(rows)
		names := make([]string, 0, len(kept))
		for _, row := range kept {
			names = append(names, row.table+"."+row.constraint)
		}
		assert.Equal(t, []string{"customers.IDKEYField_As_PKey", "customers.EMAIL_UNIQUE", "legacy.IDKEY"}, names)
	})
}
